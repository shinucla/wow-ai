package bridge

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/chelinho139/wow-ai/go-bridge/internal/autochat"
	"github.com/chelinho139/wow-ai/go-bridge/internal/capture"
	"github.com/chelinho139/wow-ai/go-bridge/internal/config"
	"github.com/chelinho139/wow-ai/go-bridge/internal/llm"
	"github.com/chelinho139/wow-ai/go-bridge/internal/protocol"
	"github.com/chelinho139/wow-ai/go-bridge/internal/publish"
	"github.com/chelinho139/wow-ai/go-bridge/internal/signals"
	"github.com/chelinho139/wow-ai/go-bridge/internal/websearch"
)

// LogFunc receives human-readable status lines for the UI.
type LogFunc func(line string)

type lane struct {
	pub *publish.Publisher
	sig *signals.Writer
}

// Engine is the core bridge loop: multi-window capture → LLM → per-instance slots.
type Engine struct {
	Cfg      config.Config
	CfgPath  string
	Log      LogFunc // always shown (game traffic, errors, warnings)
	LogDebug LogFunc // only when Settings → Debug is on
	LLM      *llm.Client
	Primer   string

	mu      sync.Mutex
	lanes   map[int]*lane
	handled map[string]map[int]bool // session → ids
	history map[string][]llm.Message
	context map[int]string      // per-instance game context
	sayBuf  map[int][]string    // per-instance /say lines waiting for the flush
	sayAt   map[int][]time.Time // arrival time of each sayBuf line, same order
	sayChat map[int]string      // per-instance addon chat id the say lines came from
	sayID   map[int]int         // per-instance id of the newest collected say record
	running bool
	cancel  context.CancelFunc
	sem     chan struct{}
	injectN int
}

// sayBufMax caps collected lines per instance so a chatty zone can't grow it forever.
const sayBufMax = 60

// Short-burst definition for the say mode's pick_best option: more than this many
// say lines arriving within sayBurstWindow. More than 3 means 4 or more.
const (
	sayBurstMaxLines = 3
	sayBurstWindow   = time.Second
)

// isShortBurst reports whether more than 3 of the timestamps fall within any
// 1-second window. Arrival order is preserved by the collector.
func isShortBurst(at []time.Time) bool {
	if len(at) <= sayBurstMaxLines {
		return false
	}
	for i := range at {
		if at[i].IsZero() {
			continue
		}
		n := 0
		for j := i; j < len(at); j++ {
			if at[j].IsZero() {
				continue
			}
			if at[j].Sub(at[i]) > sayBurstWindow {
				break
			}
			if at[j].Before(at[i]) {
				continue
			}
			n++
		}
		if n > sayBurstMaxLines {
			return true
		}
	}
	return false
}

func New(cfg config.Config, cfgPath string, log LogFunc) *Engine {
	if log == nil {
		log = func(string) {}
	}
	primer := ""
	if cfg.PrimerFile != "" {
		if b, err := os.ReadFile(cfg.PrimerFile); err == nil {
			primer = string(b)
		}
	}
	e := &Engine{
		Cfg:     cfg,
		CfgPath: cfgPath,
		Log:     log,
		LLM:     llm.New(cfg.LLM, primer),
		Primer:  primer,
		lanes:   map[int]*lane{},
		handled: map[string]map[int]bool{},
		history: map[string][]llm.Message{},
		context: map[int]string{},
		sayBuf:  map[int][]string{},
		sayAt:   map[int][]time.Time{},
		sayChat: map[int]string{},
		sayID:   map[int]int{},
		sem:     make(chan struct{}, max(1, cfg.MaxParallel)),
	}
	e.ensureLanes()
	return e
}

func (e *Engine) debug(line string) {
	if e.LogDebug != nil {
		e.LogDebug(line)
	}
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func (e *Engine) ensureLanes() {
	n := e.Cfg.MaxInstances
	if n <= 0 {
		n = 4
	}
	agent := e.Cfg.LLM.AgentName
	if agent == "" {
		agent = "api"
	}
	for i := 1; i <= n; i++ {
		if e.lanes[i] != nil {
			continue
		}
		pub := publish.New(e.Cfg.AddonDir, i, e.Cfg.Slots, e.Cfg.DefaultCwd, agent, e.Cfg.AgentIDs(), e.Cfg.ProgressWriteMs)
		pub.Log = e.Log // a failed slot write must be visible, not a silent drop
		e.lanes[i] = &lane{
			pub: pub,
			sig: &signals.Writer{
				AddonDir:    e.Cfg.AddonDir,
				Instance:    i,
				Slots:       e.Cfg.Slots,
				ActMax:      e.Cfg.ActMax,
				PresenceMax: e.Cfg.PresenceMax,
			},
		}
	}
}

func (e *Engine) lane(inst int) *lane {
	e.mu.Lock()
	defer e.mu.Unlock()
	if inst <= 0 {
		inst = 1
	}
	maxN := e.Cfg.MaxInstances
	if maxN <= 0 {
		maxN = 4
	}
	if inst > maxN {
		inst = maxN
	}
	e.ensureLanes()
	return e.lanes[inst]
}

func (e *Engine) ApplyConfig(cfg config.Config) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.Cfg = cfg
	e.LLM.Update(cfg.LLM)
	e.lanes = map[int]*lane{}
	e.ensureLanes()
	e.sem = make(chan struct{}, max(1, cfg.MaxParallel))
}

func (e *Engine) Start() error {
	e.mu.Lock()
	if e.running {
		e.mu.Unlock()
		return fmt.Errorf("already running")
	}
	ctx, cancel := context.WithCancel(context.Background())
	e.cancel = cancel
	e.running = true
	// Take everything this start needs under one lock: the UI can save settings
	// (ApplyConfig) while Start/Stop are being clicked.
	cfg := e.Cfg
	e.ensureLanes()
	lanes := make([]*lane, 0, len(e.lanes))
	for _, l := range e.lanes {
		if l != nil {
			lanes = append(lanes, l)
		}
	}
	e.mu.Unlock()

	e.debug("bridge starting (multi-instance)")
	if cfg.AddonDir == "" {
		e.Log("warning: addonDir is empty — set it in Settings")
	} else if _, err := os.Stat(filepath.Join(cfg.AddonDir, "WoWAI", "WoWAI.toc")); err != nil {
		e.Log("warning: WoWAI addon not found under addonDir")
	}
	e.debug(fmt.Sprintf("max instances: %d — each client needs /wow-ai instance N matching window order (left→right)", max(1, cfg.MaxInstances)))

	// Seed slot clocks so a Connect/hello poll can see the bridge immediately.
	for i, l := range lanes {
		if err := l.pub.Refresh(); err != nil {
			e.Log(fmt.Sprintf("startup slot refresh i%d: %v", i, err))
		}
	}

	capCh := make(chan capture.Event, 32)
	if cfg.Capture.Enabled {
		proc := cfg.Capture.ProcessName
		if proc == "" {
			proc = "Wow"
		}
		e.debug(fmt.Sprintf("capture on — watching process %q every %dms (Start required; green light alone is not enough)",
			proc, max(50, cfg.Capture.IntervalMs)))
		go capture.NewRunner().Run(ctx, cfg.Capture, cfg.MaxInstances, capCh)
	} else {
		e.Log("capture disabled — in-game strip will never be read")
	}

	go e.presenceLoop(ctx)
	go e.outboxPoll(ctx)
	go e.sayLoop(ctx)

	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case ev := <-capCh:
				e.handleCapture(ctx, ev)
			}
		}
	}()
	return nil
}

func (e *Engine) Stop() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.cancel != nil {
		e.cancel()
		e.cancel = nil
	}
	e.running = false
	e.debug("bridge stopped")
}

func (e *Engine) Running() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.running
}

func (e *Engine) presenceLoop(ctx context.Context) {
	iv := time.Duration(e.configSnapshot().PresenceIntervalMs) * time.Millisecond
	if iv < time.Second {
		iv = 30 * time.Second
	}
	t := time.NewTicker(iv)
	defer t.Stop()
	beat := func() {
		e.mu.Lock()
		lanes := make([]*lane, 0, len(e.lanes))
		for _, l := range e.lanes {
			lanes = append(lanes, l)
		}
		e.mu.Unlock()
		for _, l := range lanes {
			l.sig.PresenceBeat()
		}
	}
	beat()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			beat()
		}
	}
}

func (e *Engine) outboxPoll(ctx context.Context) {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	var lastID int
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			path := e.configSnapshot().SavedVariablesFile
			if path == "" {
				continue
			}
			data, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			job := protocol.ParseOutbox(string(data))
			if job == nil || job.ID == 0 || job.ID == lastID {
				continue
			}
			lastID = job.ID
			if job.Instance <= 0 {
				job.Instance = 1
			}
			e.debug(fmt.Sprintf("outbox message #%d via reload (instance %d)", job.ID, job.Instance))
			e.dispatch(ctx, *job)
		}
	}
}

func (e *Engine) handleCapture(ctx context.Context, ev capture.Event) {
	if ev.Info != "" {
		e.debug("capture: " + ev.Info)
		return
	}
	if ev.Warn != "" {
		e.debug("capture: " + ev.Warn)
		return
	}
	if ev.Error != "" {
		e.Log("capture error: " + ev.Error)
		return
	}
	if ev.Payload == nil {
		return
	}

	payload := string(ev.Payload)
	jobs := protocol.JobsFromStrip(int(ev.ID), payload)
	if len(jobs) == 0 {
		e.debug(fmt.Sprintf("capture: strip #%d decoded (%d bytes) but no jobs parsed", ev.ID, len(ev.Payload)))
		return
	}
	for _, j := range jobs {
		if j.Instance <= 0 {
			j.Instance = ev.Instance
		}
		if j.Instance <= 0 {
			j.Instance = 1
		}
		e.dispatch(ctx, j)
	}
}

func truncateDebug(s string, n int) string {
	s = strings.ReplaceAll(s, "\x1e", "\\x1e")
	s = strings.ReplaceAll(s, "\x1f", "\\x1f")
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// InjectOptions describes one simulated strip message for the Status tab's
// Inject test and the -inject CLI flag.
type InjectOptions struct {
	Text     string // message body
	Mode     string // assist (default), say, whisper or party
	From     string // player who spoke, prefixed the way the addon does
	Self     string // the player's own character, sent as game context
	Instance int    // 1-based client instance; 0 means 1
}

// InjectMode derives the strip flag for a mode name, so the simulated line takes
// the same dispatch path the addon's line would. Unknown names are assist.
func InjectMode(mode string) (flag, name string) {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "say":
		return "s", "say"
	case "whisper":
		return "w", "whisper"
	case "party":
		return "p", "party"
	default:
		return "", "assist"
	}
}

// injectPayload renders the wire record for one simulated line. It is separate
// from Inject so tests can check the record parses back into the same mode
// without starting an engine.
func injectPayload(id int, o InjectOptions) (payload, mode string) {
	text := strings.TrimSpace(o.Text)
	instance := o.Instance
	if instance <= 0 {
		instance = 1
	}
	// The addon sends "Name: line" for /say, so a simulated say line has to carry
	// the speaker too or the model cannot tell two players apart.
	if from := strings.TrimSpace(o.From); from != "" {
		text = from + ": " + text
	}

	flag, mode := InjectMode(o.Mode)
	flags := []string{}
	if flag != "" {
		flags = append(flags, flag)
	}
	flags = append(flags, fmt.Sprintf("i=%d", instance))

	// Self name rides as game context, which is how a real client tells the
	// bridge who the persona is. Empty means "use whatever the instance last sent".
	ctxLine := ""
	if self := strings.TrimSpace(o.Self); self != "" {
		ctxLine = "Character: " + self
		flags = append(flags, "c")
	}

	payload = fmt.Sprintf("inject\x1ftest\x1f%d\x1f\x1f%s\x1fTest\x1f", id, strings.Join(flags, ";"))
	if ctxLine != "" {
		payload += ctxLine + "\x1f"
	}
	return payload + text, mode
}

// Inject simulates a strip message for one instance (testing).
// Each call gets a fresh message id so repeats are not silently dropped.
func (e *Engine) Inject(o InjectOptions) (int, error) {
	if strings.TrimSpace(o.Text) == "" {
		return 0, fmt.Errorf("text required")
	}
	instance := o.Instance
	if instance <= 0 {
		instance = 1
	}

	e.mu.Lock()
	e.injectN++
	id := e.injectN
	e.mu.Unlock()

	payload, mode := injectPayload(id, o)
	jobs := protocol.JobsFromStrip(id, payload)
	if len(jobs) == 0 {
		e.debug("inject: payload did not parse into a job")
		return 0, fmt.Errorf("payload did not parse")
	}
	e.debug(fmt.Sprintf("inject #%d i%d [%s] from=%q self=%q", id, instance, mode, o.From, o.Self))
	ctx := context.Background()
	for _, j := range jobs {
		if j.Instance <= 0 {
			j.Instance = instance
		}
		e.dispatch(ctx, j)
	}
	return id, nil
}

func (e *Engine) already(j protocol.Job) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	key := fmt.Sprintf("%d:%s", j.Instance, j.Session)
	h := e.handled[key]
	if h == nil {
		return false
	}
	return h[j.ID]
}

func (e *Engine) mark(j protocol.Job) {
	e.mu.Lock()
	defer e.mu.Unlock()
	key := fmt.Sprintf("%d:%s", j.Instance, j.Session)
	h := e.handled[key]
	if h == nil {
		h = map[int]bool{}
		e.handled[key] = h
	}
	h[j.ID] = true
}

func (e *Engine) dispatch(ctx context.Context, j protocol.Job) {
	if j.Instance <= 0 {
		j.Instance = 1
	}
	ln := e.lane(j.Instance)
	if e.already(j) {
		// Still ACK so the addon clears the strip / stops "Sending try N/3".
		_ = ln.sig.Ack(j.ID)
		return
	}
	e.mark(j)
	if err := ln.sig.Ack(j.ID); err != nil {
		e.Log(fmt.Sprintf("ack #%d failed: %v (addonDir=%s)", j.ID, err, e.configSnapshot().AddonDir))
	}

	if j.Context {
		e.mu.Lock()
		e.context[j.Instance] = j.Ctx
		e.mu.Unlock()
	}
	if j.Hello {
		// Match Node: ack + refresh slots with a fresh bridge clock so the addon's
		// hello poll (LoadAddOn slot) can NoteBridge even when WAV signals fail.
		if err := ln.pub.Refresh(); err != nil {
			e.Log(fmt.Sprintf("hello i%d: slot refresh failed: %v", j.Instance, err))
		}
		ln.sig.PresenceBeat()
		return
	}
	if j.Forget {
		key := protocol.ChatKey(j)
		e.mu.Lock()
		delete(e.history, key)
		e.mu.Unlock()
		return
	}
	if j.NewSession {
		key := protocol.ChatKey(j)
		e.mu.Lock()
		e.history[key] = nil
		e.mu.Unlock()
	}

	// Say mode: don't answer each line. Collect it and let sayLoop hand the batch
	// to the LLM once the configured window elapses. Ack already happened above,
	// so the strip clears.
	if j.CoachFor() == protocol.CoachSay {
		e.mu.Lock()
		if len(e.sayBuf[j.Instance]) < sayBufMax {
			e.sayBuf[j.Instance] = append(e.sayBuf[j.Instance], j.Text)
			e.sayAt[j.Instance] = append(e.sayAt[j.Instance], time.Now())
		}
		e.sayChat[j.Instance] = j.Chat
		e.sayID[j.Instance] = j.ID
		e.mu.Unlock()
		e.logGame("say", "from", j.Text)
		return
	}

	e.logGame(jobChannel(j), "from", j.Text)
	go e.runJob(ctx, j)
}

// configSnapshot returns a copy of the current config under the lock, for
// goroutines that need a setting without holding e.mu for long.
func (e *Engine) configSnapshot() config.Config {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.Cfg
}

// sayLoop flushes collected /say lines to the LLM on the configured cadence.
// The interval is re-read after every flush, so a settings change takes effect
// from the next round without a restart.
func (e *Engine) sayLoop(ctx context.Context) {
	for {
		t := time.NewTimer(time.Duration(e.configSnapshot().SayCollectSeconds()) * time.Second)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
			e.flushSay(ctx)
		}
	}
}

// sayBatch is one collection window's lines for one instance, with the arrival
// time of each line (same order) for short-burst detection.
type sayBatch struct {
	lines []string
	at    []time.Time
}

// flushSay takes whatever /say lines have collected, one batch per instance. The
// buffer is cleared first so new lines collect while a reply is being written.
// Each batch is only answered SayReplyChance percent of the time; otherwise it is
// dropped, so the character speaks up now and then instead of constantly.
func (e *Engine) flushSay(ctx context.Context) {
	e.mu.Lock()
	if len(e.sayBuf) == 0 {
		e.mu.Unlock()
		return
	}
	batches := make(map[int]sayBatch, len(e.sayBuf))
	for inst, lines := range e.sayBuf {
		if len(lines) > 0 {
			batches[inst] = sayBatch{lines: lines, at: e.sayAt[inst]}
		}
	}
	e.sayBuf = map[int][]string{}
	e.sayAt = map[int][]time.Time{}
	e.mu.Unlock()

	cfg := e.configSnapshot()
	for inst, batch := range batches {
		lines := batch.lines
		if !cfg.ModeEnabled("say") {
			e.debug(fmt.Sprintf("say i%d: %d line(s) collected, say mode is off — cleared", inst, len(lines)))
			e.dropSay(inst)
			continue
		}
		if rand.Intn(100) >= cfg.SayReplyChancePct() {
			e.debug(fmt.Sprintf("say i%d: %d line(s) collected, rolled not-to-reply — cleared", inst, len(lines)))
			e.dropSay(inst)
			continue
		}
		go e.runSay(ctx, inst, batch)
	}
}

// dropSay clears the addon's wait for this batch without speaking anything, so it
// stops polling for an answer that will never come.
func (e *Engine) dropSay(inst int) { e.dropSayReply(inst, 0) }

// dropSayReply clears a say batch without speaking. replyID is the id of the batch
// being dropped; 0 means "use the newest collected line", which is only safe before
// any model call. Passing the batch's own id keeps a drop for an older batch from
// clearing the addon's wait on a newer line.
func (e *Engine) dropSayReply(inst, replyID int) {
	e.mu.Lock()
	if replyID == 0 {
		replyID = e.sayID[inst]
	}
	chatID := e.sayChat[inst]
	e.mu.Unlock()
	if replyID == 0 {
		return
	}
	ln := e.lane(inst)
	ln.pub.Publish(fmt.Sprintf("say:%d", inst), protocol.Reply{
		Chat: chatID, ID: replyID, Status: "done", Text: "",
		Cwd: e.configSnapshot().DefaultCwd, Agent: e.LLM.AgentName(), Instance: inst,
	}, true)
	_ = ln.sig.Sig(replyID)
}

// runSay asks the scholar persona about one batch of surrounding /say lines and
// publishes the answer for the addon to speak in /s.
func (e *Engine) runSay(ctx context.Context, inst int, batch sayBatch) {
	select {
	case e.sem <- struct{}{}:
		defer func() { <-e.sem }()
	case <-ctx.Done():
		return
	}

	ln := e.lane(inst)
	// Word targets, enforcement and style all come from one config snapshot so a
	// settings save can't split them across two reads.
	sayCfg := e.configSnapshot()
	enf := enforceFor(sayCfg)

	// Take this batch's ids NOW: an 8-second tool call is plenty of time for the
	// next say line to arrive, and a reply or a drop must stay tagged to the batch
	// it belongs to (a newer tag clears the addon's wait for a line we didn't answer).
	e.mu.Lock()
	gameCtx := e.context[inst]
	key := fmt.Sprintf("say:%d", inst)
	replyID := e.sayID[inst]
	chatID := e.sayChat[inst]
	hist := append([]llm.Message(nil), e.history[key]...)
	e.mu.Unlock()

	// Skip lines first: a rule like "never reply to addon cast messages" must be
	// exact, so it is enforced here instead of asking the model to stay quiet.
	lines, at := batch.lines, batch.at
	kept := make([]string, 0, len(lines))
	keptAt := make([]time.Time, 0, len(lines))
	for i, l := range lines {
		if phrase, skip := enf.Skip(l); skip {
			e.debug(fmt.Sprintf("say i%d: line filtered by skip rule %q", inst, phrase))
			continue
		}
		kept = append(kept, l)
		if i < len(at) {
			keptAt = append(keptAt, at[i])
		}
	}
	if len(kept) == 0 {
		e.debug(fmt.Sprintf("say i%d: every line was filtered by the skip rules — no reply", inst))
		e.dropSayReply(inst, replyID)
		return
	}
	lines = kept
	if len(keptAt) != len(lines) {
		keptAt = nil // timestamps missing (hand-built batch): never report a burst
	}

	// Say mode's pick_best option is only active for a short burst: more than 3
	// say lines arriving within 1 second (judged on the lines left after skip
	// rules). On any normal batch the field falls back to its default option so
	// the usual "How to answer" guidance applies unchanged.
	style := styleFor(sayCfg, "say")
	burst := false
	if style.Selections["how_to_answer"] == "pick_best" {
		burst = isShortBurst(keptAt)
		if !burst {
			sel := make(map[string]string, len(style.Selections))
			for k, v := range style.Selections {
				sel[k] = v
			}
			sel["how_to_answer"] = "" // default option
			style.Selections = sel
		}
	}

	var b strings.Builder
	for i, l := range lines {
		fmt.Fprintf(&b, "%d: %s\n", i+1, l)
	}
	prompt := strings.TrimRight(b.String(), "\n")

	// Random word target each turn (min..max from settings) so replies vary
	// instead of all matching. It goes into the prompt as a soft rule; the reply is
	// never clipped here, so a line that runs slightly long keeps its ending.
	lo, hi := sayCfg.ModeWordRange("say")
	maxWords := lo + rand.Intn(hi-lo+1)
	tools, toolHint := webToolsFor(sayCfg)
	force := len(tools) > 0 && lookupIntent(prompt)
	if len(tools) > 0 {
		e.debug(fmt.Sprintf("say i%d: web search enabled (tool calling), forced=%v", inst, force))
	}
	res, err := autochat.DecideTools(ctx, e.LLM, protocol.CoachSay, prompt, gameCtx, hist, maxWords,
		style, profileFor(sayCfg), tools, toolHint, 4, force)
	if err != nil {
		e.Log(fmt.Sprintf("say error i%d: %v", inst, err))
		return
	}
	// Show what actually came back, so a "why did it stay quiet?" is answerable from the log.
	e.debug(fmt.Sprintf("say i%d: %d line(s), burst=%v, maxWords=%d, style=%s, raw reply: %s",
		inst, len(lines), burst, maxWords, describeStyle(sayCfg, "say"), truncateDebug(res.Raw, 300)))
	text, speak := e.enforceReply(ctx, protocol.CoachSay, prompt, gameCtx, hist, maxWords,
		style, profileFor(sayCfg), enf, res, fmt.Sprintf("say i%d", inst))
	if !speak || strings.TrimSpace(text) == "" {
		e.logGame("say", "to", "(nothing to say)")
		// Tell the addon this batch is done either way, tagged with THIS batch's id,
		// so it stops waiting without cancelling a newer line.
		e.dropSayReply(inst, replyID)
		return
	}
	e.logGame("say", "to", text)

	e.mu.Lock()
	e.history[key] = append(e.history[key],
		llm.Message{Role: "user", Content: prompt},
		llm.Message{Role: "assistant", Content: text},
	)
	if len(e.history[key]) > 40 {
		e.history[key] = e.history[key][len(e.history[key])-40:]
	}
	e.mu.Unlock()

	// Reply id = the newest collected say record, which the addon already knows,
	// so its signal check pulls this answer immediately. Fall back to the clock.
	if replyID == 0 {
		replyID = int(time.Now().Unix())
	}
	ln.pub.Publish(key, protocol.Reply{
		Chat: chatID, ID: replyID, Status: "done", Text: text,
		Cwd: e.configSnapshot().DefaultCwd, Agent: e.LLM.AgentName(), Instance: inst,
		SayText: text,
	}, true)
	ln.sig.Sig(replyID)
}

func (e *Engine) runJob(ctx context.Context, j protocol.Job) {
	select {
	case e.sem <- struct{}{}:
		defer func() { <-e.sem }()
	case <-ctx.Done():
		return
	}

	ln := e.lane(j.Instance)
	key := protocol.ChatKey(j)
	agent := e.LLM.AgentName()
	cwd := protocol.ResolveCwd(j.Cwd, e.configSnapshot().DefaultCwd)

	ln.pub.Publish(key, protocol.Reply{
		Chat: j.Chat, ID: j.ID, Status: "working", Text: "…", Cwd: cwd, Agent: agent, Instance: j.Instance,
	}, true)
	ln.sig.ResetBeats(j.ID)
	ln.sig.Beat(j.ID, 1)

	e.mu.Lock()
	// Prefer this message's context snapshot; else last known for the instance
	// (addon only re-sends context when it changes).
	gameCtx := strings.TrimSpace(j.Ctx)
	if gameCtx == "" {
		gameCtx = e.context[j.Instance]
	}
	coach := j.CoachFor()
	hist := append([]llm.Message(nil), e.history[key]...)
	e.mu.Unlock()

	// Bridge-side master switch for the persona modes. With the mode off we do
	// not call the LLM; we answer "skip" so the addon stops waiting on this id.
	if (coach == protocol.CoachWhisper || coach == protocol.CoachParty) && !e.configSnapshot().ModeEnabled(jobChannel(j)) {
		channel := jobChannel(j)
		e.debug(fmt.Sprintf("#%d [%s] auto-reply is off in bridge settings — skipped", j.ID, channel))
		ln.pub.Publish(key, protocol.Reply{
			Chat: j.Chat, ID: j.ID, Status: "done", Text: "(auto-reply off)",
			Cwd: cwd, Agent: agent, Instance: j.Instance, WhisperAction: "skip",
		}, true)
		ln.sig.Sig(j.ID)
		return
	}

	// Reply-chance roll for the persona modes: a set fraction of incoming lines are
	// skipped on purpose without asking the model, like say mode's ReplyChance.
	// Whisper defaults to 100 (always ask), so this only bites when it is lowered.
	if coach == protocol.CoachWhisper || coach == protocol.CoachParty {
		mode := jobChannel(j)
		if pct := e.configSnapshot().ModeReplyChancePct(mode); pct < 100 && rand.Intn(100) >= pct {
			e.debug(fmt.Sprintf("#%d [%s] reply chance %d%% rolled skip — not asking the model", j.ID, mode, pct))
			ln.pub.Publish(key, protocol.Reply{
				Chat: j.Chat, ID: j.ID, Status: "done", Text: "(skipped: reply chance)",
				Cwd: cwd, Agent: agent, Instance: j.Instance, WhisperAction: "skip",
			}, true)
			ln.sig.Sig(j.ID)
			return
		}
	}

	var text string
	var whisperAction, whisperText string
	var err error
	switch coach {
	case protocol.CoachSay:
		// Say mode is owned by the collector (dispatch + sayLoop). A single say line
		// must never be answered here; reaching this point means a bug upstream.
		e.debug(fmt.Sprintf("#%d [say] single say line reached runJob — ignored (collector owns say mode)", j.ID))
		return
	case protocol.CoachWhisper, protocol.CoachParty:
		// Auto-whisper / auto-party — persona coaches that always produce a line.
		mode := jobChannel(j)
		modeCfg := e.configSnapshot()
		enf := enforceFor(modeCfg)
		// A skip rule is enforced here, before the model is asked, so "never reply
		// to this kind of line" holds exactly instead of being a request.
		if phrase, skip := enf.Skip(j.Text); skip {
			e.debug(fmt.Sprintf("#%d [%s] line filtered by skip rule %q", j.ID, mode, phrase))
			ln.pub.Publish(key, protocol.Reply{
				Chat: j.Chat, ID: j.ID, Status: "done", Text: "(skipped: rule)",
				Cwd: cwd, Agent: agent, Instance: j.Instance, WhisperAction: "skip",
			}, true)
			ln.sig.Sig(j.ID)
			return
		}
		e.debug(fmt.Sprintf("#%d [%s] persona coach (not assist), style=%s", j.ID, mode, describeStyle(modeCfg, mode)))
		lo, hi := modeCfg.ModeWordRange(mode)
		maxWords := lo + rand.Intn(hi-lo+1)
		var res autochat.Result
		tools, toolHint := webToolsFor(modeCfg)
		force := len(tools) > 0 && lookupIntent(j.Text)
		if len(tools) > 0 {
			e.debug(fmt.Sprintf("#%d [%s] web search enabled (tool calling), forced=%v", j.ID, mode, force))
		}
		res, err = autochat.DecideTools(ctx, e.LLM, coach, j.Text, gameCtx, hist, maxWords,
			styleFor(modeCfg, mode), profileFor(modeCfg), tools, toolHint, 4, force)
		if err == nil {
			// Show what actually came back, so a "why nothing spoken?" is answerable from the log.
			e.debug(fmt.Sprintf("#%d [%s] maxWords=%d, raw reply: %s", j.ID, mode, maxWords, truncateDebug(res.Raw, 300)))
			line, speak := e.enforceReply(ctx, coach, j.Text, gameCtx, hist, maxWords,
				styleFor(modeCfg, mode), profileFor(modeCfg), enf, res, fmt.Sprintf("#%d [%s]", j.ID, mode))
			if speak && strings.TrimSpace(line) != "" {
				text = strings.TrimSpace(line)
				whisperAction = "reply"
				whisperText = text
				e.logGame(mode, "to", text)
			} else {
				whisperAction = "skip"
				e.logGame(mode, "to", "(nothing to say)")
			}
		}
	default:
		// In-addon assist (original wow-ai): game context + assist prompt → full reply to addon.
		mode := "assist"
		if j.WhisperHelp || j.PartyHelp {
			// Defensive: CoachFor should have caught these.
			mode = "assist?"
		}
		if gameCtx == "" {
			e.debug(fmt.Sprintf("#%d [%s] no game context yet — answer may lack location/character facts", j.ID, mode))
		} else {
			e.debug(fmt.Sprintf("#%d [%s] context %d bytes", j.ID, mode, len(gameCtx)))
		}
		sys := protocol.SystemPrompt(gameCtx, e.Primer, protocol.CoachNone, protocol.Style{})
		// Tool calling is opt-in: when enabled, the model may ask for a web search
		// before answering, and the bridge runs it and feeds the results back.
		tools, toolHint := webToolsFor(e.configSnapshot())
		force := len(tools) > 0 && lookupIntent(j.Text)
		if len(tools) > 0 {
			sys += toolHint
			e.debug(fmt.Sprintf("#%d [%s] web search enabled (tool calling), forced=%v", j.ID, mode, force))
			text, err = e.LLM.ChatTools(ctx, sys, j.Text, hist, tools, 4, force)
		} else {
			text, err = e.LLM.Chat(ctx, sys, j.Text, hist)
		}
	}
	if err != nil {
		e.Log(fmt.Sprintf("error #%d: %v", j.ID, err))
		ln.pub.Publish(key, protocol.Reply{
			Chat: j.Chat, ID: j.ID, Status: "error", Text: err.Error(), Cwd: cwd, Agent: agent, Instance: j.Instance,
		}, true)
		ln.sig.Sig(j.ID)
		return
	}

	text, macros, _ := protocol.ExtractMacros(text)
	full, summary := protocol.SplitSummary(text)
	if coach != protocol.CoachNone {
		full = text
		summary = text
		macros = nil
	} else {
		out := full
		if summary != "" {
			out = summary
		}
		e.logGame("chat", "to", out)
	}

	e.mu.Lock()
	e.history[key] = append(e.history[key],
		llm.Message{Role: "user", Content: j.Text},
		llm.Message{Role: "assistant", Content: full},
	)
	if len(e.history[key]) > 40 {
		e.history[key] = e.history[key][len(e.history[key])-40:]
	}
	e.mu.Unlock()

	ln.pub.Publish(key, protocol.Reply{
		Chat: j.Chat, ID: j.ID, Status: "done", Text: full, Summary: summary,
		Cwd: cwd, Agent: agent, Macros: macros, Instance: j.Instance,
		WhisperAction: whisperAction, WhisperText: whisperText,
	}, true)
	ln.sig.Sig(j.ID)
}

func jobChannel(j protocol.Job) string {
	switch j.CoachFor() {
	case protocol.CoachWhisper:
		return "whisper"
	case protocol.CoachParty:
		return "party"
	case protocol.CoachSay:
		return "say"
	default:
		return "chat"
	}
}

// webSearchHint is appended to the assist prompt when tool calling is enabled, so
// the model knows it can check the web instead of answering from memory.
const webSearchHint = `

You have a web_search tool. Use it whenever the answer depends on current facts — stock prices, news, scores, dates, patch notes, anything that changes over time — instead of guessing. Search BEFORE you answer, in the same turn: never say you will check, look it up or get back to them later, and never promise a follow-up. Search once or twice at most, then answer in the one line or reply you were asked for. If a search fails or returns nothing useful, say plainly that you could not check; never present a guessed or remembered number as if it were current.`

// webToolsFor returns the tools a mode may call plus the prompt hint that goes with
// them. Empty when web search is off, so the no-tool path stays byte-identical.
func webToolsFor(cfg config.Config) ([]llm.Tool, string) {
	if !cfg.LLM.WebSearch {
		return nil, ""
	}
	return []llm.Tool{websearch.Tool()}, webSearchHint
}

// lookupRE spots lines that ask for something that changes over time. When one of
// these arrives with web search on, the first model call is forced to use the tool,
// because a persona model otherwise loves to answer "hold on, pulling it up" and
// never search.
var lookupRE = regexp.MustCompile(`(?i)\b(stock|stocks|share price|shares|price|prices|exchange rate|exchange rates|currency|currencies|market|markets|crypto|bitcoin|ethereum|score|scores|news|headline|headlines|weather|forecast|latest|current|right now|today'?s|patch notes|release date|who won)\b`)

func lookupIntent(text string) bool { return lookupRE.MatchString(text) }

// enforceFor turns the shared enforcement settings into protocol.Enforce. One block
// applies to every auto-reply mode (whisper, party, say).
func enforceFor(cfg config.Config) protocol.Enforce {
	noRepeat, pct, banned, skip, onViolation := cfg.Enforcement()
	return protocol.Enforce{
		NoRepeat:     noRepeat,
		RepeatMaxPct: pct,
		Banned:       banned,
		SkipLines:    skip,
		OnViolation:  onViolation,
	}
}

// enforceReply applies the post-generation checks for one persona reply. It returns
// the line to speak and whether to speak it at all (false = stay silent / skip).
// The action comes from the mode's On violation setting: retry once (default), drop
// the line, or speak it anyway. A retry costs one extra API call and only happens
// when a check actually fires.
func (e *Engine) enforceReply(ctx context.Context, coach protocol.Coach, incoming, gameCtx string,
	hist []llm.Message, maxWords int, style protocol.Style, profile protocol.Profile,
	enf protocol.Enforce, res autochat.Result, logID string) (string, bool) {

	line := strings.TrimSpace(res.Text)
	if !enf.Enabled() || line == "" {
		return line, line != ""
	}
	reason := enf.Check(line, incoming)
	if reason == "" {
		return line, true
	}
	e.debug(fmt.Sprintf("%s enforcement: rejected %q — %s", logID, truncateDebug(line, 120), reason))
	if enf.Action() == protocol.ViolationDrop {
		return "", false
	}
	if enf.Action() == protocol.ViolationSpeak {
		return line, true
	}

	retry, err := autochat.DecideRetry(ctx, e.LLM, coach, incoming, gameCtx, hist, maxWords, style, profile, line, reason)
	if err != nil {
		e.Log(fmt.Sprintf("%s enforcement retry failed: %v — keeping the first line", logID, err))
		return line, true
	}
	second := strings.TrimSpace(retry.Text)
	if second == "" {
		return line, true
	}
	if reason2 := enf.Check(second, incoming); reason2 != "" {
		e.debug(fmt.Sprintf("%s enforcement: retry still violates — %s", logID, reason2))
		if enf.Action() == protocol.ViolationDrop {
			return "", false
		}
	}
	e.debug(fmt.Sprintf("%s enforcement: retry accepted: %s", logID, truncateDebug(retry.Raw, 200)))
	return second, true
}

// styleFor turns the settings-UI Reply style dropdowns and the Rules box for a
// mode into a protocol.Style. The dropdowns are the whole persona prompt; the
// Rules and shared boxes are appended on top.
func styleFor(cfg config.Config, mode string) protocol.Style {
	return protocol.Style{
		Selections:  cfg.ModeStyleSelections(mode),
		Rules:       cfg.ModeRules(mode),
		MasterRules: cfg.Rules,
		Beliefs:     cfg.Beliefs,
	}
}

// profileFor turns the "Myself" tab fields into a protocol.Profile.
func profileFor(cfg config.Config) protocol.Profile {
	return protocol.Profile{
		About:     cfg.Profile.About,
		Interests: cfg.Profile.Interests,
		Opinions:  cfg.Profile.Opinions,
	}
}

// describeStyle is a compact "field=option ... rules=set" string for the debug
// log, so "why did it talk like that?" is answerable from the log (and "are my
// rules even reaching the model?" too). Default options are omitted.
func describeStyle(cfg config.Config, mode string) string {
	s := styleFor(cfg, mode)
	parts := make([]string, 0, len(s.Selections)+1)
	for _, f := range protocol.PersonaFields(mode) {
		if v := s.Selections[f.Key]; v != "" {
			parts = append(parts, f.Key+"="+v)
		}
	}
	if s.RulesClause() != "" {
		parts = append(parts, "rules=set")
	}
	if len(parts) == 0 {
		return "default"
	}
	return strings.Join(parts, " ")
}

// logGame writes one UI line: [HH:MM:SS] [chat|whisper|party] [from|to] game: <raw>
func (e *Engine) logGame(channel, dir, text string) {
	text = strings.Join(strings.Fields(strings.ReplaceAll(strings.ReplaceAll(text, "\r", " "), "\n", " ")), " ")
	e.Log(fmt.Sprintf("[%s] [%s] [%s] game: %s", time.Now().Format("15:04:05"), channel, dir, text))
}

func short(s string) string {
	if len(s) <= 8 {
		return s
	}
	return s[:8]
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
