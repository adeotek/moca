package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/atotto/clipboard"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/term"

	"github.com/adeotek/moca/internal/agent"
	"github.com/adeotek/moca/internal/config"
	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/provider"
	"github.com/adeotek/moca/internal/skills"
	"github.com/adeotek/moca/internal/tools"
)

type AppOptions struct {
	Start      agent.StartOptions
	ConfigPath string
	Prompts    []skills.Prompt
	// PromptDirs re-reads Prompts when a run or `!` command finishes: a
	// command written during the run (the create-command workflow) must be
	// usable without a restart. Empty = Prompts stays as given.
	PromptDirs []skills.Dir
	Home       string
	// HistoryPath is the persistent prompt history ("" = in-memory only).
	HistoryPath string
	// HintsPath is the file remembering which one-time hints were shown
	// ("" = not persisted).
	HintsPath string
	// ResumePath opens this session file (--resume/--continue) instead of
	// starting a new one.
	ResumePath string
	// Theme is the resolved color theme (§3.5): DefaultTheme with the user
	// config's tui.theme applied. Zero = the built-in palette (theme.go).
	Theme Theme
}

type hintCheckMsg struct{}

// printedMsg acknowledges that a scrollback flush reached the renderer; the
// next queued output may go out (see emit).
type printedMsg struct{}

// releaseMsg ends the pager's hold on scrollback output once the renderer has
// left the alt screen; pagerSettle is a few renderer frames.
type releaseMsg struct{}

const pagerSettle = 50 * time.Millisecond

// spinMsg advances the activity spinner; gen ties it to one run so a stale
// tick from a finished run never starts a second chain.
type spinMsg struct{ gen int }

const spinInterval = 100 * time.Millisecond

var spinFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

type model struct {
	opts  AppOptions         // Workdir/ConfigPath/Prompts/Home for rendering and commands
	start agent.StartOptions // opts.Start with Emit/Ask wired; /clear restarts from this copy
	agent *agent.Agent
	// setupReg is the registry the unconfigured TUI lists /model choices from
	// (there is no session yet to own one); see setup.go.
	setupReg *provider.Registry
	input    *Input
	ta       textarea.Model
	items    Items
	live     strings.Builder
	thinking strings.Builder
	// thinkStart is when the open thinking block's first delta arrived; the
	// item line reports the block's duration (zero when the block was not
	// accumulated from deltas — e.g. a resumed or test-built one).
	thinkStart time.Time
	running    bool
	toolBusy   string
	// toolArg is the running tool's operand (command, path, pattern) and
	// runChars the characters streamed this run (the activity row's token
	// estimate).
	toolArg  string
	runChars int
	cancel   context.CancelFunc
	approval *approvalState
	// login is the active /login//logout interaction (modal, like approval).
	login *loginState
	// pick is the active modal list picker (/model, /resume).
	pick *pickState
	// files is the workdir's file index for @mentions (nil = not loaded or
	// stale; filesLoading says a walk is in flight).
	files        []string
	filesLoading bool
	// filesGen discards a walk that was in flight when the index went stale.
	filesGen int
	// histSearch: ctrl+r is searching the prompt history (the draft is the
	// query; see dropdown.go).
	histSearch bool
	// drop is the live /command autocomplete state (derived from the draft;
	// see dropdown.go).
	drop  *dropState
	pager *pagerModel
	// help is the Ctrl+/ key list: the catalog alone on the alt screen, above
	// every other layer (see helpModel). While it is open, keys, pastes and
	// held scrollback belong to it.
	help *helpModel
	// pendingModels is a model refresh that landed while an alt-screen view
	// owned the screen. Its picker opens when the last such view closes, so a
	// list the user cannot see never owns the keyboard (Task 5 row 2).
	pendingModels *modelsRefreshedMsg
	// pasteGen tags asynchronous clipboard reads: a session switch or a lost
	// focus invalidates a read that started before it (Task 5 row 4).
	pasteGen int
	// emptyHints remembers which empty-list one-liners this session already
	// printed (ctrl+o, alt+t): repeating the key must not flood the
	// scrollback (Task 5 row 20).
	emptyHints map[string]bool
	status     StatusInfo
	width      int
	height     int
	// darkBG: the terminal's reported background (defaults dark) — picks the
	// scrollback message background variants (tea.BackgroundColorMsg).
	darkBG bool
	// kbdEnhanced: the terminal reports key disambiguation (shift+enter).
	kbdEnhanced   bool
	hintShown     bool
	lastAssistant string
	// lastTyped is when a key last edited the draft; `o`/`s`/`a`/`d` are
	// ignored shortly after, so a user mid-sentence does not answer a prompt
	// that pops up under their fingers — this pause is the only thing between
	// a typed `a` and a saved allow-always (approvalKey).
	lastTyped time.Time
	// now is the model's clock; tests inject it so approval timing is
	// deterministic.
	now func() time.Time
	// shellBusy: a `!` command is in flight; its note must not land in the
	// middle of a run (or in the session /clear is about to replace).
	// shellText is that command (for the activity row) and shellCancel
	// kills it (esc, quit).
	shellBusy   bool
	shellText   string
	shellCancel context.CancelFunc
	// compacting: a /compact request is in flight; runs and state-changing
	// commands must wait for it (it appends to the transcript).
	compacting bool
	// compactCancel aborts an in-flight /compact (esc, quit): the summary
	// request inherits the provider's full retry ladder otherwise.
	compactCancel context.CancelFunc
	// held: scrollback output produced while the alt-screen pager is open.
	// tea.Println is lost there, so it is released when the pager closes.
	held []tea.Cmd
	// runDone closes when the run goroutine returns (quit waits for the abort
	// to reach the transcript).
	runDone chan struct{}
	// outq holds scrollback output waiting for the in-flight flush to land;
	// outBusy says one is in flight (see emit).
	outq    []string
	outBusy bool
	// pipe is the ordered path into the event loop (nil in unit tests): the
	// run's completion goes through it so it cannot overtake streamed events.
	pipe *eventPipe
	// md is the markdown state (inside a code fence) of the response text
	// being printed; it resets with each run, turn and stream restart.
	md mdState
	// profile is the terminal's color support (tea.ColorProfileMsg; NO_COLOR
	// gives ASCII). Scrollback text bypasses the renderer's downsampling, so
	// flush applies it (see downsample).
	profile colorprofile.Profile
	// th is the resolved color theme (§3.5): DefaultTheme with the user
	// config's tui.theme applied — cmd resolves it before Run; a zero value
	// falls back to the built-in palette (theme.go).
	th Theme
	// blurred: the terminal reports it lost focus (tea.BlurMsg) — notifications
	// fire only then.
	blurred bool
	// lastKind is what the scrollback printed last (see printlnResponse).
	lastKind int
	// guard bounds the cursor row the inline renderer may still remember and
	// settling says a settleMsg is already scheduled (padForShrink).
	guard    padGuard
	settling bool
	// repark flips when a scrollback print is acknowledged (printedMsg): View
	// appends an invisible zero-width marker so the next frame differs from
	// the last flushed one and the inline renderer re-parks the terminal
	// cursor in the input box (after a print it leaves the cursor on the
	// frame's top row — the panel separator or the input's rule — and skips
	// flushing an unchanged view, so the caret sat there until a keystroke).
	repark bool
	// runStart, runGen and spin drive the activity line: when the run began,
	// which run's ticks are live, and the spinner frame.
	runStart time.Time
	runGen   int
	spin     int
	// sessionUsed: the current session holds something worth resuming (a
	// run, a `!` note, or it was resumed); the exit line then names it.
	sessionUsed bool
	// quitting: the program is exiting; the last frame drops the input box
	// so the exit line lands below the status bar, not over a stale draft.
	quitting bool
}

// quitHintMsg re-renders once the ctrl+c quit window has passed, dropping
// the "press ctrl+c again" hint.
type quitHintMsg struct{}

// notifyAfter is how long a run must take before finishing it notifies an
// unfocused terminal.
const notifyAfter = 30 * time.Second

// notify asks the terminal to alert the user — only when it has reported
// losing focus (a focused user is already looking). OSC 9 is the desktop
// notification escape most modern terminals understand; the bell is the
// fallback for the rest.
func (m *model) notify(text string) tea.Cmd {
	if !m.blurred {
		return nil
	}
	switch m.start.Config.TUI.Notify {
	case "off":
		return nil
	case "bell":
		return tea.Raw("\a")
	}
	return tea.Raw("\x1b]9;" + strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1 // no control bytes inside the escape
		}
		return r
	}, text) + "\a")
}

// thinkingHint is appended to a printed thinking line: the scrollback is
// immutable, so the full reasoning opens in the pager.
const thinkingHint = " · alt+t to read"

// approvalIdle is the typing pause required before `o`/`s`/`a`/`d` answer a prompt.
const approvalIdle = 700 * time.Millisecond

// inputChrome is the number of terminal rows the input box leaves for the
// rest of the screen: it grows with the draft but never past height minus
// this, so the frame always fits and the top of the scrollback stays visible.
// Longer drafts scroll inside the box.
const inputChrome = 8

// frameChrome is what every frame spends outside the panel, the live region
// and the draft box: the two input rules and the two status rows. draftFloor
// is the draft box's floor — the input never disappears, it only scrolls.
const (
	frameChrome = 4
	draftFloor  = 1
)

// guardWindow is the gap between Views that proves the renderer flushed the
// earlier frame: frames are drawn at most one frame interval apart, so after
// guardWindow the previous View is what the renderer remembers. A shorter gap
// means the Views may coalesce and only the burst's last one gets drawn (see
// padForShrink); it comfortably exceeds the renderer's flush interval.
const guardWindow = 60 * time.Millisecond

// padGuard tracks cursor rows across Views for padForShrink. lastRow is the
// row of the most recent View, prevRow the row of the last View before the
// current burst of Views, and burstRow the deepest row seen within the burst.
// A gap of at least guardWindow between Views starts a new burst: by then the
// renderer has certainly flushed the earlier frame, so its row is the one it
// remembers; within a burst the remembered row is still prevRow.
type padGuard struct {
	lastRow  int
	lastAt   time.Time
	prevRow  int
	burstRow int
}

// settleMsg re-renders once the shrink-guard window has passed, dropping the
// padding rows (see padForShrink).
type settleMsg struct{}

// dim and bold are attributes, not colors — every color comes from the
// model's theme (theme.go, §3.5).
var (
	dim  = lipgloss.NewStyle().Faint(true)
	bold = lipgloss.NewStyle().Bold(true)
)

func newModel(o AppOptions, a *agent.Agent) *model {
	ta := textarea.New()
	ta.ShowLineNumbers = false
	// No prompt prefix: the input area renders the text alone (§11).
	ta.Prompt = ""
	ta.Placeholder = "Ask moca anything…  (/ commands · @ files · ctrl+/ keys)"
	// The box grows and shrinks with the draft, from one row up to what fits
	// on screen (MaxHeight follows the window size), then scrolls.
	// MaxContentHeight lifts the legacy rule that also blocks newlines once
	// MaxHeight logical lines exist (MaxHeight then only sizes the viewport).
	// The default cursor-line highlight (a black band) is dropped. The cursor
	// is the terminal's own (see View).
	th := resolvedTheme(o.Theme)
	ta.DynamicHeight, ta.MinHeight, ta.MaxHeight, ta.MaxContentHeight = true, 1, 8, 10000
	ta.SetVirtualCursor(false)
	ta.Focus()
	m := &model{opts: o, start: o.Start, agent: a, input: NewInput(), ta: ta, now: time.Now, darkBG: true, profile: colorprofile.TrueColor, th: th}
	m.styleInput()
	m.input.LoadHistory(loadHistory(o.HistoryPath, o.Start.Workdir))
	m.refreshStatus()
	return m
}

// styleInput applies the theme's input styles for the current background
// variant: the default cursor-line band is dropped and the placeholder is
// muted text. newModel calls it once; every background report calls it again
// (the textarea keeps its styles, so a variant change must be pushed in).
func (m *model) styleInput() {
	st := textarea.DefaultStyles(true)
	st.Focused.CursorLine = lipgloss.NewStyle()
	st.Focused.Placeholder = m.th.mutedStyle(m.darkBG)
	st.Blurred.Placeholder = m.th.mutedStyle(m.darkBG)
	m.ta.SetStyles(st)
}

func (m *model) syncTextarea() { m.ta.SetValue(m.input.Buffer()) }
func (m *model) pullTextarea() { m.input.SetBuffer(m.ta.Value()) }

// emit queues s for the scrollback and returns the command that prints it
// (nil while an earlier flush is still in flight — that flush's
// acknowledgement sends the queue on). Bubble Tea runs every command Update
// returns on its own goroutine, so two plain tea.Println commands returned by
// back-to-back Updates — a burst of streamed lines — can reach the renderer
// out of order. One flush at a time, acknowledged through printedMsg, keeps
// the scrollback in emission order.
func (m *model) emit(s string) tea.Cmd {
	m.outq = append(m.outq, s)
	if m.outBusy {
		return nil
	}
	return m.flush()
}

// flush takes the whole queue as one print followed by its acknowledgement.
func (m *model) flush() tea.Cmd {
	if len(m.outq) == 0 {
		m.outBusy = false
		return nil
	}
	body := m.downsample(strings.Join(m.outq, "\n"))
	m.outq, m.outBusy = nil, true
	return tea.Sequence(tea.Println(body), func() tea.Msg { return printedMsg{} })
}

// downsample converts scrollback text to what the terminal can show:
// 256/16-color approximations of the truecolor bands, no colors at all under
// NO_COLOR (bold and faint stay), plain text for a non-terminal. tea.Println
// writes its string as is — the renderer only downsamples what it draws
// itself.
func (m *model) downsample(s string) string {
	if m.profile == colorprofile.TrueColor || m.profile == colorprofile.Unknown {
		return s
	}
	var sb strings.Builder
	w := &colorprofile.Writer{Forward: &sb, Profile: m.profile}
	w.WriteString(s)
	return sb.String()
}

// println prints a trusted or already-styled line into the scrollback.
func (m *model) println(s string) tea.Cmd {
	m.lastKind = kindNotice
	return m.emit(s)
}

// printlnContent is println for untrusted content (model output, tool output,
// user input, error strings): control bytes are neutralized so the terminal
// never interprets them. Styled lines must use println — running lipgloss
// output through Sanitize would display the escape codes as text.
func (m *model) printlnContent(s string) tea.Cmd {
	m.lastKind = kindNotice
	return m.emit(Sanitize(s))
}

func (m *model) refreshStatus() {
	m.status.Version = config.Version
	m.status.Cwd = AbbrevHome(m.opts.Start.Workdir, m.opts.Home)
	if m.agent == nil {
		return
	}
	st := m.agent.Status()
	m.status.Model, m.status.Effort = st.Model.Qualified(), st.Effort
	// Window is the model's advertised window (what `ctx` reports); the
	// percent and pressure use the effective working window, whose cap gets
	// its own segment (v0.8.3 briefly showed the cap as the model's window).
	m.status.Window, m.status.Used = st.Window, st.ContextTokens
	m.status.Effective = st.EffectiveWindow
	if m.status.Window == 0 {
		m.status.Window = st.EffectiveWindow
	}
	m.status.Trigger = st.Trigger
	if m.status.Trigger == 0 {
		m.status.Trigger = st.EffectiveWindow
	}
	if m.status.Trigger == 0 {
		m.status.Trigger = m.status.Window
	}
	m.status.In = st.Usage.Input + st.Usage.CacheRead + st.Usage.CacheWrite
	m.status.Out, m.status.Cost, m.status.Sub = st.Usage.Output, st.Cost, st.Sub
	m.status.CostUnknown = !st.Model.CostKnown
}

func (m *model) branchCmd() tea.Cmd {
	dir := m.opts.Start.Workdir
	return func() tea.Msg { b, d, g := GitBranch(dir); return branchMsg{b, d, g} }
}

func (m *model) Init() tea.Cmd {
	// RequestBackgroundColor asks the terminal for its background (OSC 11);
	// the reply arrives as tea.BackgroundColorMsg and picks the message
	// background variants. No reply (unsupported terminal) keeps the dark
	// default set in newModel.
	// The setup notice rides the welcome's OWN print (§3.5): a second print
	// landing while the first frame is still being drawn loses a line — the
	// renderer's erase counts a frame that has not rendered yet and the
	// notice takes the greeting's row.
	welcome := m.welcomeText()
	if m.unconfigured() {
		welcome += "\n" + m.setupNotice()
	}
	return tea.Batch(m.println(welcome), m.branchCmd(), tea.RequestBackgroundColor, tea.Tick(500*time.Millisecond, func(time.Time) tea.Msg { return hintCheckMsg{} }))
}

// welcomeText opens the scrollback of a session: title + version, then the
// greeting. It prints before the terminal reports its background, so the
// product name always takes the dark variant's accent — a `both.accent`
// override reaches it, a `light.accent` one cannot (scrollback is immutable).
func (m *model) welcomeText() string {
	bar := m.th.ruleStyle(m.darkBG).Render("┃")
	muted := m.th.mutedStyle(m.darkBG)
	return bar + " " + m.th.accentStyle(m.darkBG).Render("moca") + " " + muted.Render(config.Version) + "\n" +
		bar + " " + "How can I help you today?" + "\n" +
		bar + " " + muted.Render("/help commands · /model switch · shift+tab mode · ctrl+/ keys")
}

// commitLive moves every completed line out of the live buffer and returns
// them; the trailing partial line stays live.
func (m *model) commitLive() []string {
	s := m.live.String()
	var lines []string
	for {
		i := strings.IndexByte(s, '\n')
		if i < 0 {
			break
		}
		lines = append(lines, s[:i])
		s = s[i+1:]
	}
	m.live.Reset()
	m.live.WriteString(s)
	return lines
}

func (m *model) startRun(text string) tea.Cmd {
	return m.startRunTyped(text, "")
}

// startRunTyped starts a run carrying the typed part of its prompt (a
// template body or a skill message is not what the user typed — Decision 15).
func (m *model) startRunTyped(text, typed string) tea.Cmd {
	a := m.agent
	return m.startRunWith(text, func(ctx context.Context) (agent.Outcome, error) {
		return a.RunWith(ctx, text, agent.RunOpts{Typed: typed})
	})
}

// startRunWith starts a run echoing label as the user line; run is the
// agent call (Run, or RunPlan for /execute).
func (m *model) startRunWith(label string, run func(context.Context) (agent.Outcome, error)) tea.Cmd {
	if m.agent == nil {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.running, m.cancel = true, cancel
	done := make(chan struct{})
	m.runDone = done
	m.live.Reset()
	m.md = mdState{}
	m.thinking.Reset()
	m.toolBusy, m.toolArg, m.runChars = "", "", 0
	m.sessionUsed = true
	spin := m.beginActivity()
	pipe := m.pipe
	return tea.Batch(tea.Sequence(m.printlnUser(userMarker+label), func() tea.Msg {
		defer close(done)
		out, err := run(ctx)
		msg := runDoneMsg{out: out, err: err}
		if pipe != nil {
			pipe.send(msg) // behind every event the run emitted
			return nil
		}
		return msg
	}), spin)
}

// busy reports whether the activity row is up: a run, a /compact or a `!`
// command is in flight.
func (m *model) busy() bool { return m.running || m.compacting || m.shellBusy }

// beginActivity restarts the activity row's clock and spinner for a new
// run, compaction or `!` command and returns its first tick.
func (m *model) beginActivity() tea.Cmd {
	m.runStart, m.spin = m.now(), 0
	m.runGen++
	return m.spinTick()
}

// spinTick schedules the next spinner frame of the current activity.
func (m *model) spinTick() tea.Cmd {
	gen := m.runGen
	return tea.Tick(spinInterval, func(time.Time) tea.Msg { return spinMsg{gen} })
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.ta.MaxHeight = max(1, msg.Height-inputChrome)
		m.ta.SetWidth(composerInnerWidth(msg.Width)) // also re-fits the box height
		if m.help != nil {
			m.help.resize(msg.Width, msg.Height)
		}
		if m.pager != nil {
			m.pager.resize(msg.Width, msg.Height)
		}
		return m, nil
	case releaseMsg:
		if m.altScreen() {
			return m, nil // reopened, or another alt-screen view is still up: keep holding
		}
		return m, m.release()
	case settleMsg:
		m.settling = false
		return m, nil
	case quitHintMsg:
		return m, nil // the re-render drops an expired hint
	case printedMsg:
		m.outBusy = false
		m.repark = !m.repark
		return m, m.hold(m.flush())
	case spinMsg:
		if !m.busy() || msg.gen != m.runGen {
			return m, nil
		}
		m.spin = (m.spin + 1) % len(spinFrames)
		return m, m.spinTick()
	case tea.ColorProfileMsg:
		m.profile = msg.Profile
		return m, nil
	case tea.FocusMsg:
		m.blurred = false
		return m, nil
	case tea.BlurMsg:
		m.blurred = true
		// A clipboard read still in flight belongs to the window the user
		// just left: drop it rather than paste into a draft they did not see
		// (Task 5 row 4).
		m.pasteGen++
		return m, nil
	case tea.KeyboardEnhancementsMsg:
		m.kbdEnhanced = msg.SupportsKeyDisambiguation()
		return m, nil
	case tea.BackgroundColorMsg:
		m.darkBG = msg.IsDark()
		m.styleInput()
		return m, nil
	case hintCheckMsg:
		if m.kbdEnhanced {
			return m, nil
		}
		// The placeholder always names the fallback; the scrollback hint is
		// shown once per machine, not on every launch.
		m.ta.Placeholder = "Ask moca anything…  (ctrl+j newline · / commands)"
		if m.hintShown || hintSeen(m.opts.HintsPath, "shiftEnter") {
			return m, nil
		}
		m.hintShown = true
		markHint(m.opts.HintsPath, "shiftEnter")
		return m, m.hold(m.printlnMuted("hint: this terminal can't report shift+enter; use alt+enter or ctrl+j for a newline (shown once)"))
	case tea.PasteMsg:
		if m.help != nil {
			// The key list owns the keyboard: a paste lands in its query field
			// only while that is being typed, never in the draft behind it.
			m.help.paste(msg.Content)
			return m, nil
		}
		if m.pager != nil {
			// The pager owns the keyboard; a paste lands in the query field
			// only while it is being typed, as one sanitized line.
			m.pager.paste(msg.Content)
			return m, nil
		}
		if m.login != nil {
			switch m.login.step {
			case loginEnterKey:
				m.login.appendKey(msg.Content)
				return m, nil
			case loginBusy:
				// Falls through: the paste lands in the composer so the
				// redirect URL or code can be sent with enter.
			default:
				return m, nil
			}
		}
		if m.pick != nil {
			m.pick.paste(msg.Content)
			return m, nil
		}
		// Insert at the cursor like typed text; a chip's marker goes there too.
		m.ta.InsertString(m.input.Prepare(msg.Content))
		m.pullTextarea()
		m.lastTyped = m.now()
		return m, nil
	case tea.KeyPressMsg:
		if helpChord(msg) {
			// Intercepted before every modal layer (picker, login, approval,
			// pager): the chord is the one key that works everywhere, and the
			// list it toggles is a static modal over whatever is behind it.
			return m, m.toggleHelp()
		}
		if m.help != nil {
			// The overlay is the topmost layer: it owns the keyboard until it
			// closes, and nothing behind it is answered meanwhile.
			return m, m.helpKey(msg)
		}
		if m.pager != nil {
			// Routed before every modal state: View draws the pager alone
			// over the alt screen, so it is the layer the user sees and the
			// one that must own the keyboard (Task 5 row 2, minimal form).
			return m, m.pagerKey(msg)
		}
		if m.login != nil {
			return m, m.loginKey(msg)
		}
		if m.pick != nil {
			return m, m.pickKey(msg)
		}
		return m, m.handleKey(msg)
	case agentEventMsg:
		return m, m.hold(m.handleAgent(msg.e))
	case clipboardPasteMsg:
		return m, m.applyClipboard(msg)
	case runDoneMsg:
		took := m.now().Sub(m.runStart)
		cmd := m.hold(m.handleRunDone(msg))
		if took >= notifyAfter {
			cmd = tea.Batch(cmd, m.notify("moca: run finished"))
		}
		return m, cmd
	case approvalMsg:
		m.approval = &approvalState{approvalMsg: msg}
		// The prompt takes the keyboard: a history search or an open dropdown
		// from the composer is not carried into it (Task 5 row 6), where esc
		// means "deny" and tab would rewrite an invisible draft.
		m.histSearch = false
		m.drop = nil
		return m, m.notify("moca: approval needed — allow `" + Sanitize(msg.q.Subject) + "`?")
	case loginProgressMsg:
		if m.login == nil {
			return m, nil
		}
		return m, m.hold(m.printlnContent(msg.line))
	case loginDoneMsg:
		return m, m.hold(m.handleLoginDone(msg))
	case logoutDoneMsg:
		return m, m.hold(m.handleLogoutDone(msg))
	case modelsRefreshedMsg:
		m.status.Transient = ""
		if m.altScreen() {
			// The pager (or the key list) owns the screen: a picker opened now
			// would be invisible yet own the keys. Hold the refresh until the
			// last alt-screen view closes (Task 5 row 2).
			pending := msg
			m.pendingModels = &pending
			return m, nil
		}
		return m, m.applyModelsRefreshed(msg)
	case modelsClearedMsg:
		m.status.Transient = ""
		return m, m.hold(m.modelsClearedReport(msg))
	case filesLoadedMsg:
		if msg.gen != m.filesGen {
			return m, nil // started before the index went stale
		}
		m.files, m.filesLoading = msg.files, false
		if m.files == nil {
			m.files = []string{} // loaded, but empty: do not walk again every key
		}
		return m, nil
	case branchMsg:
		m.status.Branch, m.status.Dirty, m.status.Git = msg.branch, msg.dirty, msg.git
		return m, nil
	case shellDoneMsg:
		return m, m.hold(m.handleShellDone(msg))
	case compactDoneMsg:
		return m, m.hold(m.handleCompactDone(msg))
	}
	return m, nil
}

// altScreen reports an alt-screen body view on screen: the pager or the Ctrl+/
// key list. Held scrollback output is released only when the last one closes.
func (m *model) altScreen() bool { return m.pager != nil || m.help != nil }

// hold defers a scrollback print while an alt-screen view is open: Bubble Tea
// writes tea.Println into the alt buffer, where it is lost.
func (m *model) hold(cmd tea.Cmd) tea.Cmd {
	if !m.altScreen() || cmd == nil {
		return cmd
	}
	m.held = append(m.held, cmd)
	return nil
}

// release returns the held output as one ordered command.
func (m *model) release() tea.Cmd {
	if len(m.held) == 0 {
		return nil
	}
	c := tea.Sequence(m.held...)
	m.held = nil
	return c
}

// quit cancels an in-flight run or compaction (its abort/return is recorded
// before exit) and exits.
func (m *model) quit() tea.Cmd {
	m.quitting = true
	if m.login != nil {
		m.login.shutdown()
		m.login = nil
	}
	if m.compactCancel != nil {
		m.compactCancel()
	}
	if m.shellCancel != nil {
		m.shellCancel()
	}
	if m.cancel != nil {
		m.cancel()
	}
	return tea.Quit
}

// waitRun gives the cancelled run goroutine a moment to record its abort.
func (m *model) waitRun(d time.Duration) {
	if m.runDone == nil {
		return
	}
	select {
	case <-m.runDone:
	case <-time.After(d):
	}
}

func (m *model) forward(k tea.KeyPressMsg) tea.Cmd {
	ta, cmd := m.ta.Update(k)
	m.ta = ta
	m.pullTextarea()
	m.lastTyped = m.now()
	return tea.Batch(cmd, m.maybeLoadFiles())
}

func (m *model) handleKey(k tea.KeyPressMsg) tea.Cmd {
	if m.help != nil {
		// Defensive like the pager branch below: Update routes a visible key
		// list first, so a direct caller must not reach the composer either.
		return m.helpKey(k)
	}
	if m.pager != nil {
		// Defensive: Update routes a visible pager first; a direct caller must
		// not fall through to the composer either.
		return m.pagerKey(k)
	}
	if m.approval != nil {
		if cmd, handled := m.approvalKey(k); handled {
			return cmd
		}
		// Anything else (typing, enter, ctrl+c…) behaves as usual: the input
		// box is never dead while a prompt is shown.
	}
	if d := m.dropdown(); d != nil {
		if cmd, handled := m.dropdownKey(d, k); handled {
			return cmd
		}
	}
	switch k.String() {
	case "ctrl+v":
		// The clipboard belongs to the composer: read it here, insert at the
		// cursor through the paste path (Task 5 row 4).
		return m.pasteClipboard()
	case "enter":
		return m.submit()
	case "shift+enter", "alt+enter", "ctrl+j":
		m.ta.InsertString("\n")
		m.pullTextarea()
		return nil
	case "esc":
		if m.compacting && m.compactCancel != nil {
			m.compactCancel()
			return nil
		}
		if m.shellBusy && m.shellCancel != nil {
			m.shellCancel()
			return nil
		}
		if m.running && m.cancel != nil {
			m.cancel()
		}
		return nil
	case "ctrl+c":
		return m.ctrlC()
	case "ctrl+o":
		if m.approval != nil {
			// The pending question's whole command (the panel shows a few lines).
			m.openPager(Item{Kind: "approval", Line: "? `" + Sanitize(m.approval.q.Subject) + "` awaits approval — the whole command", Body: Sanitize(m.approval.q.Detail)})
			return nil
		}
		if it, ok := m.items.Last(); ok {
			m.openPager(it)
			return nil
		}
		// A key that looks dead is a bug: say what there is to see, once —
		// a held key must not flood the scrollback (Task 5 row 20).
		return m.emptyNotice("tools", "No tool output yet")
	case "alt+t":
		if it, ok := m.items.LastOfKind("thinking"); ok {
			m.openPager(it)
			return nil
		}
		return m.emptyNotice("thinking", "No thinking block in this session")
	case "shift+tab":
		return m.cycleMode()
	case "ctrl+t":
		return m.cycleEffort()
	case "ctrl+r":
		if m.login != nil || m.pager != nil || m.busy() {
			return nil
		}
		m.histSearch = !m.histSearch
		m.drop = nil
		return nil
	case "alt+p":
		m.input.ToggleChips()
		m.syncTextarea()
		return nil
	case "up":
		if m.ta.Line() == 0 && (!strings.Contains(m.input.Buffer(), "\n") || m.input.FromHistory()) && m.input.HistoryPrev() {
			m.syncTextarea()
			return nil
		}
		return m.forward(k)
	case "down":
		if m.ta.Line() >= m.ta.LineCount()-1 && (!strings.Contains(m.input.Buffer(), "\n") || m.input.FromHistory()) && m.input.HistoryNext() {
			m.syncTextarea()
			return nil
		}
		return m.forward(k)
	}
	return m.forward(k)
}

// emptyNotice prints a muted one-liner for a key whose list is empty, at most
// once per session and kind: the mode badge and the panel above the input are
// never touched, the note only lands in the scrollback above them.
func (m *model) emptyNotice(kind, text string) tea.Cmd {
	if m.emptyHints == nil {
		m.emptyHints = map[string]bool{}
	}
	if m.emptyHints[kind] {
		return nil
	}
	m.emptyHints[kind] = true
	return m.printlnMuted(text)
}

// ctrlC clears a non-empty draft, or arms quit on an empty one (a second
// press within a second quits); the armed state shows a hint until it
// expires.
func (m *model) ctrlC() tea.Cmd {
	m.histSearch = false
	if m.input.CtrlC(m.now()) {
		return m.quit()
	}
	m.syncTextarea()
	if m.input.QuitArmed(m.now()) {
		return tea.Tick(time.Second+50*time.Millisecond, func(time.Time) tea.Msg { return quitHintMsg{} })
	}
	return nil
}

func (m *model) openPager(it Item) {
	m.pager = newPager(it, max(20, m.width), max(6, m.height), m.th.colors(m.darkBG).Accent)
}

// pagerKey routes a key to the visible pager. The pager is the topmost input
// layer — View draws it alone, over the alt screen — so it owns the keyboard
// even while a picker or login state exists behind it. `[`/`]` switch items
// only outside the search field: while the query is being typed they are
// literal characters.
func (m *model) pagerKey(k tea.KeyPressMsg) tea.Cmd {
	if !m.pager.typing {
		switch k.String() {
		case keyItemPrev:
			m.switchItem(-1)
			return nil
		case keyItemNext:
			m.switchItem(+1)
			return nil
		}
	}
	open, cmd := m.pager.update(k)
	if !open {
		m.pager = nil
		return m.closeAltScreen(cmd)
	}
	return cmd
}

// closeAltScreen ends an alt-screen view: it schedules the release of the
// held scrollback — not at once, because the renderer leaves the alt screen on
// its next flush and a Println that lands before that is written to the alt
// screen and lost (see releaseMsg; the release is a no-op while another
// alt-screen view is up) — and consumes a model refresh deferred while the
// view owned the screen, so its picker opens on the way back (Task 5 row 2).
// Every close path shares it: the pager's keys, the key list's keys and the
// ctrl+/ toggle, so no close can leak the request to an unrelated one.
//
// The deferred refresh's picker is model state and opens at once, but whatever
// it prints (a failed listing's warning) is scrollback output like every other
// held line: it joins m.held and leaves with the releaseMsg tick, never into
// the alt buffer the renderer has not left yet.
func (m *model) closeAltScreen(cmd tea.Cmd) tea.Cmd {
	if pend := m.releasePendingModels(); pend != nil {
		m.held = append(m.held, pend)
	}
	return tea.Batch(cmd, tea.Tick(pagerSettle, func(time.Time) tea.Msg { return releaseMsg{} }))
}

// helpChord reports the key-list toggle in both wire spellings the decoder
// produces for the chord (F9): `ESC[47;5u` arrives as ctrl+/, `ESC[95;5u` and
// the legacy 0x1f byte as ctrl+_. Bare /, ? and _ are ordinary typing and are
// never matched — nor is ctrl+o.
func helpChord(k tea.KeyPressMsg) bool {
	switch k.String() {
	case "ctrl+/", "ctrl+_":
		return true
	}
	return false
}

// helpModel is the Ctrl+/ key list: the catalog alone on the alt screen. It is
// a pagerModel with n == 0 — unnumbered, so its header drops the `[/] prev/next`
// hint — and the two views share one search, one scroll and one close
// implementation. `[`/`]` do nothing over it: the item route is pagerKey's
// switch, which helpKey never calls, not a branch pagerModel.update has.
// Nothing behind it is touched (a pager's offset and query, a picker's
// selection, an approval), so closing restores the origin exactly.
type helpModel struct{ pagerModel }

// helpPendingHint is the overlay's pending-approval segment. Unlike the pager's
// it names its own chord, because the chord is what returns to the question.
const helpPendingHint = "⚠ approval pending — ctrl+/ or q returns"

// newHelpOverlay builds the key list for the current size. Its body is the
// catalog /help ends with (keyBindingsText) — the same content, both left for
// the viewport's soft wrap — so the two surfaces cannot disagree.
func newHelpOverlay(km keyMaps, w, h int, accent string) *helpModel {
	body := keyBindingsText(keyCatalog(km))
	// The same body view the pager builds: one constructor, so the two
	// alt-screen views cannot drift.
	vp := newBodyView(w, h, accent)
	vp.SetContent(body)
	return &helpModel{pagerModel{vp: vp, title: "Key bindings", body: body, pendingHint: helpPendingHint}}
}

// newCommandHelpOverlay builds the /help overlay: commands, prompts, skills
// and the same key bindings catalog on the alt screen, so closing it leaves
// nothing in the scrollback. cmdStyle paints the command column (the theme's
// helpCmd blue, v0.7.11); the pager keeps the style off while a search
// highlight is drawn (see pagerModel.styledContent).
func newCommandHelpOverlay(prompts []skills.Prompt, sk []skills.Skill, km keyMaps, w, h int, accent string, cmdStyle func(string) string) *helpModel {
	body := helpText(prompts, sk, km)
	styled := helpTextAt(prompts, sk, km, cmdStyle, 0)
	vp := newBodyView(w, h, accent)
	vp.SetContent(styled)
	return &helpModel{pagerModel{vp: vp, title: "Help", body: body, styledContent: styled, pendingHint: helpPendingHint}}
}

// toggleHelp opens or closes the key list. Opening costs nothing behind it:
// the catalog is static binding data, so a draft, a picker or an approval is
// left exactly as it was.
func (m *model) toggleHelp() tea.Cmd {
	if m.help != nil {
		m.help = nil
		return m.closeAltScreen(nil)
	}
	m.help = newHelpOverlay(m.keyMaps(), max(20, m.width), max(6, m.height), m.th.colors(m.darkBG).Accent)
	return nil
}

// helpKey routes a key to the key list. The body keys are pagerModel.update's
// (search, n/N, g/G, q/esc); `ctrl+c` closes there like q and never reaches
// m.ctrlC() behind the screen, where it would clear or quit a draft the user
// cannot see (V2-11).
func (m *model) helpKey(k tea.KeyPressMsg) tea.Cmd {
	open, cmd := m.help.update(k)
	if !open {
		m.help = nil
		return m.closeAltScreen(cmd)
	}
	return cmd
}

// switchItem opens the item delta places away in the live list, resolved at
// keypress time so an item appended while the pager is open is reachable. A
// boundary — or an unnumbered approval pager — is a no-op that leaves scroll
// and search state intact. The switch reuses openPager: a fresh pager starts
// at the top with no query, the alt screen stays, and held scrollback prints
// keep holding (only a close releases them).
func (m *model) switchItem(delta int) {
	if m.pager == nil || m.pager.n == 0 {
		return
	}
	it, ok := m.items.Get(m.pager.n + delta)
	if !ok {
		return
	}
	m.openPager(it)
}

// submit classifies and dispatches the input line (enter).
//
// Classification comes first: a refusal must never destroy what the user
// wrote. The composer is cleared and the line remembered only once the input
// is actually accepted — a draft (paste chips included) refused during a
// /compact or a `!` command stays editable, and a `!` line refused while a
// run, a /compact or another shell command is in flight is never consumed or
// echoed either (Task 5 row 7).
func (m *model) submit() tea.Cmd {
	text := m.input.Text()
	if strings.TrimSpace(text) == "" {
		return nil
	}
	parsed, err := ParseInput(text, m.opts.Prompts, m.agentSkills())
	if err != nil {
		return m.printlnError("error: " + err.Error())
	}
	if parsed.Kind == KindText || parsed.Kind == KindPrompt || parsed.Kind == KindSkill {
		// Text is refused here, before the composer is touched. A run
		// accepts it as steering instead, so only the two idle refusals
		// count.
		if !m.running {
			if m.compacting {
				return m.println("a /compact is still running — wait for it to finish")
			}
			if m.shellBusy {
				return m.refuseBusy()
			}
		}
	}
	if parsed.Kind == KindShell {
		// The shell arm refuses here for the same reason, before the same
		// clear: a refused `!` keeps its draft, its history and a quiet
		// scrollback, and only an accepted submission is consumed and
		// echoed (Task 5 row 7). `!!` is local-only and always runs.
		if m.running {
			// `!` output enters the transcript; appending it between a tool
			// batch's results would diverge from the wire ordering the
			// rebuild guarantees.
			return m.printlnContent("finish or interrupt the run first (esc) — !! runs locally now")
		}
		if m.compacting {
			// A note appended while a compaction summarizes could be excluded
			// from the summary (and land before the cut boundary, vanishing
			// from the rebuilt context).
			return m.println("a /compact is still running — wait for it to finish")
		}
		if m.shellBusy {
			return m.refuseBusy()
		}
	}
	m.acceptInput(text)
	switch parsed.Kind {
	case KindText, KindPrompt, KindSkill:
		if m.unconfigured() {
			// Nothing can run yet; the red notice says how to fix it. The
			// input is consumed: the notice is the answer to it.
			return m.printlnSetupNotice()
		}
		typed := typedText(parsed) // a template body or a skill message is not what the user typed
		if m.running {
			if m.agent != nil {
				m.agent.Steer(parsed.Text, typed)
			}
			return m.printlnMuted("↳ queued: " + firstLineOf(parsed.Text))
		}
		return m.startRunTyped(parsed.Text, typed)
	case KindCommand:
		if parsed.Name == "help" {
			// /help opens on the alt screen like Ctrl+/ so closing it leaves
			// nothing in the scrollback.
			return m.runCommand(parsed)
		}
		// A submitted command echoes into the scrollback as a user message
		// (same `❯` band) before it runs, so the transcript reads as
		// everything the user sent — refusals and output follow it.
		return tea.Sequence(m.printlnUser(userMarker+text), m.runCommand(parsed))
	case KindShell, KindShellLocal:
		// Shell input echoes like any other input; the command itself is
		// not repeated above its output.
		return tea.Sequence(m.printlnUser(userMarker+text), m.submitShell(parsed))
	}
	return nil
}

// acceptInput consumes the submitted draft: it clears the composer (and its
// paste chips), remembers the line for ↑ and persists it. Only an accepted
// input reaches this point.
func (m *model) acceptInput(text string) {
	m.input.Submit()
	m.histSearch = false
	appendHistory(m.opts.HistoryPath, m.opts.Start.Workdir, text)
	m.syncTextarea()
}

// submitShell starts an accepted `!` / `!!` command. The refusals live in
// submit, before the composer is touched: by the time this runs the line has
// been accepted.
func (m *model) submitShell(parsed Parsed) tea.Cmd {
	switch parsed.Kind {
	case KindShell:
		m.shellBusy, m.shellText = true, parsed.Text
		return tea.Batch(m.shellCmd(false, parsed.Text), m.beginActivity())
	case KindShellLocal:
		return m.shellCmd(true, parsed.Text)
	}
	return nil
}

// refuseRunning guards commands that mutate the running conversation: when
// one must not run now it returns the explanation to print and true. (The
// print command can be nil while earlier output is in flight, so the bool —
// not the command — says whether the request was refused.)
func (m *model) refuseRunning() (tea.Cmd, bool) {
	switch {
	case m.shellBusy:
		return m.refuseBusy(), true
	case m.compacting:
		return m.println("a /compact is still running — wait for it to finish"), true
	case m.running:
		return m.println("finish or interrupt the run first (esc)"), true
	}
	return nil, false
}

func (m *model) refuseBusy() tea.Cmd {
	return m.println("a ! command is still running — wait for it to finish")
}

// runCodemode is /codemode: toggle the stage-only codemode ninth tool for
// this session (between runs; optional on|off). Only a session whose
// codemode.mode is off can toggle — config on/mixed already controls the
// surface. The frozen system prompt does not change; the declared tool list
// does, so the next request forfeits the prompt cache.
func (m *model) runCodemode(args string) tea.Cmd {
	if cmd, refused := m.refuseRunning(); refused {
		return cmd
	}
	on, fixed := m.agent.Codemode()
	if fixed {
		return m.printlnContent(fmt.Sprintf("codemode is controlled by codemode.mode %q in the config — /codemode only toggles the stage-only tool on an off session", m.start.Config.CodemodeMode()))
	}
	arg := strings.ToLower(strings.TrimSpace(args))
	want := !on
	switch arg {
	case "":
	case "on":
		want = true
	case "off":
		want = false
	default:
		return m.println("usage: /codemode [on|off]  — toggle the stage-only codemode tool for this session")
	}
	if want == on {
		if on {
			return m.printlnContent("codemode is already on — the stage-only ninth tool is active")
		}
		return m.printlnContent("codemode is already off — the eight direct tools")
	}
	if err := m.agent.SetCodemode(want); err != nil {
		return m.printlnError("error: " + err.Error())
	}
	if want {
		return m.printlnContent("codemode on — stage-only ninth tool active (bulk multi-file work); the tool list changed, so the prompt cache is forfeited on the next request")
	}
	return m.printlnContent("codemode off — back to the eight direct tools")
}

func (m *model) runCommand(c Parsed) tea.Cmd {
	switch c.Name {
	case "resume":
		return m.runResume(c.Args)
	case "sessions":
		return m.runSessions()
	case "login":
		return m.runLogin(c.Args)
	case "logout":
		return m.runLogout(c.Args)
	case "help":
		cmdStyle := func(s string) string { return m.th.helpCmdStyle(m.darkBG).Render(s) }
		m.help = newCommandHelpOverlay(m.opts.Prompts, m.allSkills(), m.keyMaps(), max(20, m.width), max(6, m.height), m.th.colors(m.darkBG).Accent, cmdStyle)
		return nil
	case "exit":
		return m.quit()
	case "copy":
		if m.lastAssistant == "" {
			return m.printlnMuted("nothing to copy yet")
		}
		// Rune count, not bytes: a non-ASCII answer must not claim a bigger
		// clipboard payload than it has (Task 5 row 3).
		return tea.Sequence(tea.SetClipboard(m.lastAssistant), m.printlnMuted(fmt.Sprintf("copied %d chars (OSC 52)", utf8.RuneCountInString(m.lastAssistant))))
	case "show":
		n, err := strconv.Atoi(c.Args)
		if err != nil {
			return m.println("usage: /show <n>")
		}
		it, ok := m.items.Get(n)
		if !ok {
			return m.println(fmt.Sprintf("no item #%d yet", n))
		}
		m.openPager(it)
		return nil
	}
	if m.unconfigured() {
		if c.Name == "model" {
			return m.runModelSetup(c.Args)
		}
		// Everything below needs a session; the red notice says how.
		return m.printlnSetupNotice()
	}
	st := m.agent.Status()
	switch c.Name {
	case "model":
		if cmd, refused := m.refuseRunning(); refused {
			if c.Args == "" {
				// Listing is harmless mid-run; only the switch is refused.
				return m.printlnContent(m.modelList(st.Model.Qualified()))
			}
			return cmd
		}
		if c.Args == "" {
			// Stale-while-revalidate: a fresh cache (24 h) costs no network
			// call, a stale one refetches in the background and the picker
			// opens when the result lands (the ollama path always did this).
			m.status.Transient = "reading models…"
			a := m.agent
			return func() tea.Msg {
				ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
				defer cancel()
				return modelsRefreshedMsg{err: a.RefreshModels(ctx)}
			}
		}
		return m.switchModel(c.Args)
	case "clear-models-cache":
		if cmd, refused := m.refuseRunning(); refused {
			return cmd
		}
		// The current model's provider is re-read at once (a network call,
		// so off the loop); its name is read here, on the UI goroutine.
		prov := st.Model.Provider
		m.status.Transient = "re-reading " + prov + " models…"
		a := m.agent
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			defer cancel()
			rep, err := a.ClearModelsCache(ctx, prov)
			return modelsClearedMsg{rep: rep, err: err}
		}
	case "effort":
		if c.Args == "" {
			return m.printlnContent(fmt.Sprintf("effort %s — supported: %s", AbbrevEffort(st.Effort), supportedEfforts(st.Model)))
		}
		if cmd, refused := m.refuseRunning(); refused {
			return cmd
		}
		want, err := llm.ParseEffort(c.Args)
		if err != nil {
			return m.printlnError("error: " + err.Error())
		}
		got, err := m.agent.SetEffort(want)
		if err != nil {
			return m.printlnError("error: " + err.Error())
		}
		m.refreshStatus()
		note := ""
		if got != want {
			note = fmt.Sprintf(" (clamped from %s)", want)
		}
		return m.printlnContent("effort " + AbbrevEffort(got) + note)
	case "hard":
		if cmd, refused := m.refuseRunning(); refused {
			return cmd
		}
		on, err := m.agent.ToggleHard()
		if err != nil {
			return m.printlnError("error: " + err.Error())
		}
		m.refreshStatus()
		s := m.agent.Status()
		if on {
			return m.printlnContent(fmt.Sprintf("hard mode on: %s · %s (prompt cache forfeited)", s.Model.Qualified(), AbbrevEffort(s.Effort)))
		}
		return m.printlnContent(fmt.Sprintf("hard mode off: back to %s · %s (prompt cache forfeited)", s.Model.Qualified(), AbbrevEffort(s.Effort)))
	case "mode":
		return m.runMode(c.Args)
	case "plan":
		if cmd, refused := m.refuseRunning(); refused {
			return cmd
		}
		if req := strings.TrimSpace(c.Args); req != "" {
			// `/plan <request>` plans it now (mode on if it was off); the
			// plain toggle prints via PlanChanged. The request is the user's
			// own words — carried as Typed like every other typed start
			// (Decision 15), even though plan mode exercises none of it.
			if !m.agent.Plan() {
				m.agent.SetPlan(true)
			}
			return m.startRunTyped(req, req)
		}
		m.agent.SetPlan(!m.agent.Plan()) // PlanChanged prints + refreshes
		return nil
	case "codemode":
		return m.runCodemode(c.Args)
	case "goal":
		return m.runGoal(c.Args)
	case "remember":
		if cmd, refused := m.refuseRunning(); refused {
			return cmd
		}
		text := strings.TrimSpace(c.Args)
		if text == "" {
			return m.println("usage: /remember <text>  — ask moca to record this as a project skill")
		}
		if !m.agent.SelfManagedSkills() { // the agent's answer: switch + trust + the resume rule
			return m.println("self-managed skills are off for this session — enable `skills.selfManaged` in " +
				config.ConfigFile() + " and restart moca (the workdir must also be trusted; /clear alone will not re-read the config)")
		}
		if m.agent.Plan() {
			return m.printlnError("error: plan mode is on (writes are confined to docs/plans/) — /plan to turn it off, then /remember")
		}
		a := m.agent // captured here, like every other run starter: the closure runs off the UI goroutine
		return m.startRunWith("/remember "+text, func(ctx context.Context) (agent.Outcome, error) {
			return a.Remember(ctx, text) // arms the user signal (Decision 11); the transcript keeps the typed command
		})
	case "execute":
		if cmd, refused := m.refuseRunning(); refused {
			return cmd
		}
		path, extra, _ := strings.Cut(strings.TrimSpace(c.Args), " ")
		if path == "" {
			return m.println("usage: /execute <plan.md> [instructions]")
		}
		if m.agent.Plan() {
			return m.printlnError("error: plan mode is on (writes are confined to docs/plans/) — /plan to turn it off, then /execute")
		}
		a := m.agent
		return m.startRunWith("/execute "+strings.TrimSpace(c.Args), func(ctx context.Context) (agent.Outcome, error) {
			return a.RunPlanWith(ctx, path, extra, agent.RunOpts{Typed: extra})
		})
	case "clear":
		if cmd, refused := m.refuseRunning(); refused {
			return cmd
		}
		return m.restartSession()
	case "compact":
		if cmd, refused := m.refuseRunning(); refused {
			return cmd
		}
		m.compacting = true
		// The activity row already says "compacting… · esc to cancel": a
		// transient in the cost field would say it twice (Task 5 row 17).
		return tea.Batch(m.compactCmd(), m.beginActivity())
	case "cost":
		u := st.Usage
		cost := fmt.Sprintf("$%.4f", st.Cost)
		switch {
		case st.Sub:
			cost = "subscription"
		case !st.Model.CostKnown:
			// The status bar's rule: a model with no published price is
			// never billed as $0.0000.
			cost = "cost unknown (the provider publishes no price)"
		}
		return m.println(fmt.Sprintf("in %s (fresh %s · cache read %s · cache write %s) · out %s · %s",
			FmtTokens(u.Input+u.CacheRead+u.CacheWrite), FmtTokens(u.Input), FmtTokens(u.CacheRead), FmtTokens(u.CacheWrite), FmtTokens(u.Output), cost))
	case "undo":
		// /undo writes the worktree: it belongs with every other mutating
		// command behind the mid-run refusal (Task 5 row 8). A run's own
		// edits must not be rolled back under it.
		if cmd, refused := m.refuseRunning(); refused {
			return cmd
		}
		msg, err := m.agent.Undo()
		if err != nil {
			return m.printlnError("error: " + err.Error())
		}
		return m.printlnContent(msg)
	}
	return m.println("unknown command /" + c.Name)
}

// cycleEffort is ctrl+t: the next effort level the current model
// supports, wrapping around — the quick form of /effort for the one knob most
// worth tuning per task. Refused where /effort is.
func (m *model) cycleEffort() tea.Cmd {
	if m.agent == nil {
		return nil
	}
	if cmd, refused := m.refuseRunning(); refused {
		return cmd
	}
	st := m.agent.Status()
	var levels []llm.Effort
	for _, e := range llm.Efforts {
		if _, ok := st.Model.ThinkingLevelMap[e]; ok {
			levels = append(levels, e)
		}
	}
	if len(levels) < 2 {
		return m.printlnMuted("this model has no effort levels to cycle")
	}
	next := levels[(slices.Index(levels, st.Effort)+1)%len(levels)] // not found (-1) → the first
	got, err := m.agent.SetEffort(next)
	if err != nil {
		return m.printlnError("error: " + err.Error())
	}
	m.refreshStatus()
	return m.printlnMuted("effort " + AbbrevEffort(got))
}

// modelList is the plain listing of /model during a run (the picker is
// modal and a switch is refused then anyway).
// modelsClearedReport is /clear-models-cache's scrollback line: what was
// deleted, then what the re-read of the current model's provider found. A
// failed re-read is not an error — the provider's models stay as they were.
func (m *model) modelsClearedReport(msg modelsClearedMsg) tea.Cmd {
	if msg.err != nil {
		return m.printlnError("error: " + msg.err.Error())
	}
	rs := msg.rep.Rescan
	line := fmt.Sprintf("models cache cleared: %d providers, %d models", msg.rep.Providers, msg.rep.Models)
	switch {
	case rs.Provider == "":
	case rs.Err != nil:
		return m.printlnWarn(fmt.Sprintf("%s — %s could not be re-read (%v); its models stay as they were", line, rs.Provider, rs.Err))
	case len(rs.Models) == 0:
		line += fmt.Sprintf(" — %s has no model list to re-read", rs.Provider)
	default:
		line += fmt.Sprintf(" — %s re-read now (%d models)", rs.Provider, len(rs.Models))
	}
	return m.printlnContent(line + "; the others refetch on the next /model")
}

func (m *model) modelList(cur string) string {
	var lines []string
	for _, mo := range m.agent.ActiveModels() {
		mark := "  "
		if mo.Qualified() == cur {
			mark = "* "
		}
		lines = append(lines, mark+mo.Qualified())
	}
	return strings.Join(lines, "\n")
}

// clipboardPasteMsg carries the result of a clipboard read off the UI
// goroutine. The composer reads the clipboard itself (ctrl+v): Bubbles'
// textarea answers the same key with a private pasteMsg the app never sees, so
// the paste used to vanish (Task 5 row 4).
type clipboardPasteMsg struct {
	text string
	err  error
	gen  int
}

// readClipboard reads the system clipboard — atotto/clipboard, the reader
// Bubbles' textarea already uses (a direct require since Task 5 row 4). Tests
// replace it with a fake: no unit test touches the real clipboard.
var readClipboard = clipboard.ReadAll

// pasteClipboard starts a clipboard read off the UI goroutine, tagged with the
// paste generation it was started in.
func (m *model) pasteClipboard() tea.Cmd {
	read, gen := readClipboard, m.pasteGen
	return func() tea.Msg {
		s, err := read()
		return clipboardPasteMsg{text: s, err: err, gen: gen}
	}
}

// applyClipboard inserts a finished read at the cursor through the same
// Prepare/paste-chip path a bracketed paste takes. The read is asynchronous,
// so it is dropped when the draft's context changed while it ran — a session
// switch or a lost focus (pasteGen), or a layer that hides the draft (the key
// list, the pager, the login wizard, a picker): pasting into a draft the user
// cannot see is exactly what the guard prevents. A pending approval is not
// such a layer — the draft stays visible and editable under the prompt, so a
// paste lands there like typing does. A failed read keeps the draft and names
// the terminal's own paste, which still works where no clipboard helper is
// installed.
func (m *model) applyClipboard(msg clipboardPasteMsg) tea.Cmd {
	if msg.gen != m.pasteGen || m.help != nil || m.pager != nil || m.login != nil || m.pick != nil {
		return nil
	}
	if msg.err != nil {
		return m.printlnMuted("clipboard read failed (" + msg.err.Error() + ") — paste with your terminal's own paste (ctrl+shift+v or the middle button)")
	}
	if msg.text == "" {
		return nil
	}
	m.ta.InsertString(m.input.Prepare(msg.text))
	m.pullTextarea()
	m.lastTyped = m.now()
	return nil
}

// applyModelsRefreshed reports a finished model refresh: the warning (a
// provider that could not be listed) and the picker. Callers route it here
// only when no modal owns the keys.
func (m *model) applyModelsRefreshed(msg modelsRefreshedMsg) tea.Cmd {
	if m.busy() || m.pick != nil || m.login != nil || m.approval != nil {
		// A pending approval owns the keyboard from the moment it
		// appears: a picker over it would offer an enter that chooses
		// an unseen model mid-question, and its panel would hide the
		// command the user is being asked about.
		return nil
	}
	var warn tea.Cmd
	if msg.err != nil {
		// The listing still opens: cloud models and declared ones work.
		warn = m.printlnWarn("warning: " + msg.err.Error())
	}
	if m.unconfigured() {
		// Setup mode: the discovery refreshed m.setupReg.
		return tea.Batch(m.hold(warn), m.openSetupModelPicker())
	}
	m.openModelPicker(m.agent.Status().Model.Qualified())
	return m.hold(warn)
}

// releasePendingModels opens the picker of a refresh deferred by an
// alt-screen view. It runs when such a view closes: while another one still
// covers the screen the request keeps waiting, and a layer the user has
// entered since (a picker, a login, an approval, a run) supersedes it.
func (m *model) releasePendingModels() tea.Cmd {
	if m.pendingModels == nil || m.altScreen() {
		return nil
	}
	msg := *m.pendingModels
	m.pendingModels = nil
	return m.applyModelsRefreshed(msg)
}

// openModelPicker lists every model, the current one preselected; models of
// a provider with no credential are marked (picking one reports the missing
// key rather than switching).
func (m *model) openModelPicker(cur string) {
	// Only providers that can actually run are offered (Review Focus 7); the
	// current model is always listed, even if its provider went inactive
	// (a revoked key) — otherwise the user could not see where they are.
	models := m.agent.ActiveModels()
	if st := m.agent.Status(); st.Model.ID != "" &&
		!slices.ContainsFunc(models, func(x provider.Model) bool { return x.Qualified() == cur }) {
		models = append(models, st.Model)
	}
	items, cursor := modelPickItems(models, cur, m.agent.HasCredential)
	p := &pickState{title: "switch to which model?  (prompt cache is forfeited)", cancelNote: "model unchanged", onChoose: m.switchModel}
	p.items, p.cursor = items, cursor
	m.openPicker(p)
}

// modelPickItems labels a model list for a picker: models of a provider with
// no credential are marked, cur (when set) is preselected — and with no
// current model (the first-run picker) the cursor lands on the first
// credentialed model, so the choices that can actually run sit under the hand.
func modelPickItems(models []provider.Model, cur string, check func(string) bool) ([]pickItem, int) {
	items := make([]pickItem, 0, len(models))
	creds := map[string]bool{}
	cursor, firstReady := -1, -1
	for i, mo := range models {
		q := mo.Qualified()
		ok, seen := creds[mo.Provider]
		if !seen {
			ok = check(q)
			creds[mo.Provider] = ok
		}
		label := q
		switch {
		case q == cur:
			label += "  — current"
			cursor = i
		case !ok:
			label += "  — no key (/login " + mo.Provider + ")"
		}
		if ok && firstReady < 0 {
			firstReady = i
		}
		items = append(items, pickItem{key: q, label: label})
	}
	if cursor < 0 {
		cursor = max(0, firstReady)
	}
	return items, cursor
}

// switchModel is /model <id>.
func (m *model) switchModel(q string) tea.Cmd {
	if err := m.agent.SetModel(q, ""); err != nil {
		return m.printlnError("error: " + err.Error())
	}
	m.refreshStatus()
	s := m.agent.Status()
	return m.printlnContent(fmt.Sprintf("switched to %s · effort %s (prompt cache forfeited)", s.Model.Qualified(), AbbrevEffort(s.Effort)))
}

// reloadPrompts re-reads the prompt-template dirs and the agent's skills
// when a run or `!` command finishes: the agent can write a new command or
// skill during a run (the create-command / self-configure workflows), and
// both must be usable without a restart. An empty PromptDirs (unit tests,
// callers that pass literal prompts) leaves Prompts alone; the skill reload
// runs whenever an agent exists.
func (m *model) reloadPrompts() {
	if len(m.opts.PromptDirs) > 0 {
		m.opts.Prompts = skills.LoadPrompts(m.opts.PromptDirs)
	}
	if m.agent != nil {
		m.agent.ReloadSkills()
	}
}

// compactCmd runs a manual compaction off the event loop. The Compacted
// event (through the pipe) prints the result; the done message only reports
// refusals and errors. esc/quit cancel it through compactCancel.
func (m *model) compactCmd() tea.Cmd {
	a := m.agent
	ctx, cancel := context.WithCancel(context.Background())
	m.compactCancel = cancel
	return func() tea.Msg {
		return compactDoneMsg{err: a.Compact(ctx)}
	}
}

func (m *model) handleCompactDone(msg compactDoneMsg) tea.Cmd {
	m.compacting = false
	m.compactCancel = nil
	m.status.Transient = ""
	m.refreshStatus()
	switch {
	case msg.err == nil:
		return nil // the Compacted event line reports the result
	case errors.Is(msg.err, context.Canceled):
		return m.printlnMuted("compaction cancelled")
	case errors.Is(msg.err, agent.ErrNothingToCompact):
		return m.printlnMuted("nothing to compact")
	default:
		return m.printlnError("error: " + msg.err.Error())
	}
}

func (m *model) restartSession() tea.Cmd {
	// Start the replacement first: on failure the old session must stay
	// open and wired, or the next submit appends onto a closed writer.
	// The replacement keeps the model/effort in use (hard mode exits to its
	// saved pair); m.start.Config already holds the commands approved with [A].
	opts := m.start
	if m.agent != nil {
		mo, ef := m.agent.Carry()
		opts.Model, opts.Effort = mo, string(ef)
	}
	a, err := agent.Start(opts)
	if err != nil {
		return m.printlnError("error: " + err.Error())
	}
	// A deferred session that never got a prompt has no file (§8): only a
	// created one "stays resumable".
	note := fmt.Sprintf("new session %s", a.Session().ID8())
	if m.agent != nil {
		if m.agent.Session().Created() {
			note += " (previous stays resumable)"
		}
		m.agent.Close()
	}
	m.agent = a
	m.start = opts
	m.sessionUsed = false
	m.items.Reset()
	m.live.Reset()
	m.md = mdState{}
	m.thinking.Reset()
	// /copy names the *open* session's answer: a new, empty session has
	// nothing to copy until it answers something itself (Task 5 row 3).
	m.lastAssistant = ""
	// A clipboard read started in the old session must not land here, the
	// one-time empty-list notes belong to the session they were shown in, and
	// a model refresh held for an alt-screen close is dropped: it names the
	// session it was requested in, and its picker must not pop over the new
	// one's transcript (Task 5 row 2).
	m.pasteGen++
	m.emptyHints = nil
	m.pendingModels = nil
	m.status.Transient = ""
	m.refreshStatus()
	// The bar's branch survives /clear; re-resolve it for the new session.
	return tea.Sequence(m.printlnMuted(note), m.branchCmd())
}

// shellCmd runs a `!`/`!!` command off the event loop; a `!` one can be
// killed with esc (shellCancel).
func (m *model) shellCmd(local bool, cmd string) tea.Cmd {
	wd := m.opts.Start.Workdir
	env := tools.ShellEnv(os.Environ(), config.EnvRefs(m.opts.Start.Config))
	ctx, cancel := context.WithCancel(context.Background())
	if !local {
		m.shellCancel = cancel
	}
	return func() tea.Msg {
		defer cancel()
		out, err := tools.RunShell(ctx, wd, env, cmd, 30*time.Second)
		return shellDoneMsg{local: local, cmd: cmd, out: out, err: err}
	}
}

func (m *model) handleShellDone(msg shellDoneMsg) tea.Cmd {
	// A `!` command can edit prompt templates (and create files): pick the
	// change up.
	m.reloadPrompts()
	m.invalidateFiles()
	if !msg.local {
		m.shellBusy, m.shellText, m.shellCancel = false, "", nil
	}
	var lines []string
	// esc (or quit) killed it: show what it printed, but do not hand an
	// abandoned command to the model.
	cancelled := errors.Is(msg.err, context.Canceled)
	if msg.err != nil && !cancelled {
		lines = append(lines, "error: "+Sanitize(msg.err.Error()))
		return m.println(strings.Join(lines, "\n"))
	}
	body := tools.Truncate(msg.out.Output, 30_000)
	if b := strings.TrimRight(Sanitize(body), "\n"); b != "" {
		lines = append(lines, b)
	}
	exit := fmt.Sprintf("[exit %d]", msg.out.ExitCode)
	switch {
	case msg.out.TimedOut:
		exit = "[timed out after 30s — process group killed]"
	case cancelled:
		exit = "[interrupted — process group killed]"
	}
	lines = append(lines, exit)
	if !msg.local && !cancelled {
		if m.agent == nil {
			lines = append(lines, "(not added to the transcript — no provider configured)")
		} else {
			note := "$ " + msg.cmd + "\n" + body + "\n" + exit
			m.sessionUsed = true
			if err := m.agent.AddNote(note); err != nil {
				lines = append(lines, "error: "+Sanitize(err.Error()))
			}
		}
	}
	return m.println(strings.Join(lines, "\n"))
}

func (m *model) handleAgent(e agent.Event) tea.Cmd {
	switch e := e.(type) {
	case agent.TextDelta:
		// The thinking block that preceded this text is done: close it into
		// its item line FIRST, so the scrollback reads thinking → response.
		flush := m.flushThinking()
		m.runChars += len(e.Text)
		m.live.WriteString(e.Text)
		var commit tea.Cmd
		if lines := m.commitLive(); len(lines) > 0 {
			commit = m.printlnResponse(strings.Join(lines, "\n"))
		}
		return tea.Sequence(flush, commit)
	case agent.ThinkingDelta:
		m.runChars += len(e.Text)
		if m.thinking.Len() == 0 {
			m.thinkStart = m.now()
		}
		m.thinking.WriteString(e.Text)
		return nil
	case agent.StreamReset:
		m.live.Reset()
		m.md = mdState{}
		m.thinking.Reset()
		return m.printlnMuted("[stream interrupted — retrying]")
	case agent.ToolStart:
		m.toolBusy, m.toolArg = e.Call.Name, toolArgSummary(e.Call)
		// A tool call ends any open thinking block: print its line before
		// the tool's own item (which lands on ToolEnd).
		return m.flushThinking()
	case agent.ToolEnd:
		m.toolBusy, m.toolArg = "", ""
		it := m.items.AddTool(e.Call, e.Result, m.width)
		m.refreshStatus()
		item := m.printItem(it.Line, e.Result.IsError)
		if e.Call.Name == "edit" && !e.Result.IsError {
			if prev := diffPreview(m.th, m.darkBG, e.Result.Detail, m.width, diffPreviewRows); prev != "" {
				return tea.Sequence(item, m.emit(prev))
			}
		}
		return item
	case agent.TurnEnd:
		m.toolBusy = ""
		var cmds []tea.Cmd
		if rest := m.live.String(); rest != "" {
			cmds = append(cmds, m.printlnResponse(rest))
		}
		m.live.Reset()
		m.md = mdState{}
		cmds = append(cmds, m.flushThinking())
		if t := llm.TextOf(e.Message); t != "" {
			// A text-less final turn keeps the previous answer for /copy.
			m.lastAssistant = t
		}
		m.status.Transient = ""
		m.refreshStatus()
		cmds = append(cmds, m.branchCmd())
		m.invalidateFiles() // the turn may have created files; re-index on the next @
		return tea.Sequence(cmds...)
	case agent.Retry:
		m.status.Transient = fmt.Sprintf("retry %d/%d · %s", e.Notice.Attempt, e.Notice.Max, e.Notice.Wait.Round(1e8))
		return nil
	case agent.Warning:
		return m.printlnWarn("warning: " + e.Text)
	case agent.ContextPressure:
		m.refreshStatus()
		return m.printlnMuted(fmt.Sprintf("⋯ context pressure: %s/%s tokens (trigger %s) — continuing below the ceiling", FmtTokens(e.Input), FmtTokens(e.Ceiling), FmtTokens(e.Threshold)))
	case agent.Note:
		return m.printlnMuted(e.Text)
	case agent.Compacted:
		m.status.Transient = ""
		m.refreshStatus()
		return m.printlnMuted(fmt.Sprintf("⋯ compacted: %s → %s tokens", FmtTokens(e.TokensBefore), FmtTokens(e.TokensAfter)))
	case agent.Resumed:
		m.sessionUsed = true
		head := m.printlnMuted(fmt.Sprintf("resumed %s (%d messages)", e.ID8, e.Messages))
		if m.agent == nil {
			return head
		}
		// /copy follows the session: seed the last answer from the whole
		// history, not the replayed window (which is cut at replayTurns).
		m.lastAssistant = lastAssistantText(m.agent.History())
		return tea.Sequence(head, m.replay(m.agent.History(), replayTurns, m.agent.NudgeTexts()))
	case agent.SteeringApplied:
		return m.printlnMuted("↳ sent: " + strings.Join(e.Texts, " · "))
	case agent.ModeChanged:
		m.refreshStatus()
		line, isRed := modeNotice(e.Mode, e.Plan)
		if isRed {
			return m.println(m.th.alertStyle(m.darkBG).Render(line))
		}
		return m.printlnMuted(line)
	case agent.PlanChanged:
		m.refreshStatus()
		if e.On {
			return m.println(m.th.planStyle(m.darkBG).Render("plan mode on: runs write an implementation plan to docs/plans/ — every other write is refused (shell/mcp/web inspect as usual)"))
		}
		return m.println("plan mode off")
	case agent.GoalChanged:
		return m.goalNotice(e)
	}
	return nil
}

// flushThinking closes the open thinking block (if any) into a numbered item
// and prints its line — in place, before whatever follows: the response text,
// a tool item, the turn end. Waiting for TurnEnd (the old behaviour) stranded
// the line after the response it preceded.
func (m *model) flushThinking() tea.Cmd {
	if m.thinking.Len() == 0 {
		return nil
	}
	dur := time.Duration(0)
	if !m.thinkStart.IsZero() {
		dur = m.now().Sub(m.thinkStart)
	}
	it := m.items.AddThinking(m.thinking.String(), dur)
	m.thinking.Reset()
	m.thinkStart = time.Time{}
	return m.printItem(it.Line+thinkingHint, false)
}

func (m *model) handleRunDone(msg runDoneMsg) tea.Cmd {
	m.running, m.cancel = false, nil
	m.toolBusy = ""
	// The run may have written a slash command (the create-command
	// workflow): it must be usable now, without a restart.
	m.reloadPrompts()
	var cmds []tea.Cmd
	// The completion is queued behind the run's events (eventPipe.send), so
	// every delta has been handled by now. Flush the trailing partial line
	// unconditionally: on an errored/interrupted run it is the visible tail of
	// what the model streamed (display-only; the transcript holds the
	// persisted text) — leaving it in the live region would freeze it there
	// and the next run would silently drop it.
	if m.live.Len() > 0 {
		cmds = append(cmds, m.printlnResponse(m.live.String()))
	}
	m.live.Reset()
	m.md = mdState{}
	m.thinking.Reset()
	// A run that dies mid-retry (/clear aside) must not leave the transient
	// in the cost field.
	m.status.Transient = ""
	if m.agent != nil {
		if left := m.agent.TakeSteering(); len(left) > 0 {
			m.input.Prepend(left)
			m.syncTextarea()
		}
	}
	if msg.err != nil {
		if errors.Is(msg.err, context.Canceled) {
			cmds = append(cmds, m.printlnMuted("[interrupted]"))
		} else {
			cmds = append(cmds, m.printlnError("error: "+msg.err.Error()))
		}
	}
	m.refreshStatus()
	cmds = append(cmds, m.branchCmd())
	return tea.Sequence(cmds...)
}

func (m *model) View() tea.View {
	if m.quitting {
		// The last frame keeps the status bar (the session's final numbers)
		// and drops the input box and hints; the trailing blank row is where
		// the exit line prints. Padding keeps it from shrinking under the
		// remembered cursor row (padForShrink).
		body := m.rule() + m.statusLine() + "\n"
		rows := strings.Count(body, "\n") + 1
		return tea.NewView(body + m.padForShrink(rows, rows-1))
	}
	if m.help != nil {
		// The key list is the topmost layer: drawn over the alt screen with the
		// same keyboard flags as the composer and the pager (row 6b's pairing —
		// every alt-screen view carries them).
		v := tea.NewView(m.help.view(m.approval != nil))
		v.AltScreen = true
		v.KeyboardEnhancements = tea.KeyboardEnhancements{ReportAllKeysAsEscapeCodes: true, ReportAlternateKeys: true}
		v.ReportFocus = true
		return v
	}
	if m.pager != nil {
		v := tea.NewView(m.pager.view(m.approval != nil))
		v.AltScreen = true
		// The same keyboard flags as the composer view: leaving the alt screen
		// must not drop the all-keys/alternate-key reporting the composer
		// asked for (a shifted symbol would lose its shift on the way back).
		v.KeyboardEnhancements = tea.KeyboardEnhancements{ReportAllKeysAsEscapeCodes: true, ReportAlternateKeys: true}
		v.ReportFocus = true
		return v
	}
	var sb strings.Builder
	// The quit-armed hint is a frame row like any other when it is up.
	quitHint := m.input.QuitArmed(m.now())
	hintRows := 0
	if quitHint {
		hintRows = 1
	}
	// One frame budget (Task 5 row 10): the two input rules and the two status
	// rows are fixed, the quit hint takes its row when armed, and the draft box
	// never falls below its floor; the panel and the live region share what is
	// left. The panel is built first — the live region is scrollback that has
	// not committed yet, so it may only use the rows the panel leaves — and it
	// is told how many rows it may spend in all: a streaming response reserves
	// one, so an approval's command detail (the one flexible part of a panel)
	// gives way before the live text or the draft do. The live region itself
	// gives way to zero before the draft floor (Task 5 row 9).
	liveReserve := 0
	if m.live.Len() > 0 {
		liveReserve = 1
	}
	panelBudget := -1 // no height known yet: the panel keeps its natural rows
	if m.height > 0 {
		panelBudget = max(0, m.height-frameChrome-draftFloor-hintRows-liveReserve)
	}
	panel := m.panelBlock(panelBudget)
	panelRows := strings.Count(panel, "\n")
	liveRows := 0
	if m.live.Len() > 0 {
		live := m.liveResponse(m.live.String())
		if m.height > 0 {
			live = tailRows(live, max(0, m.height-frameChrome-draftFloor-hintRows-panelRows))
		}
		if live != "" {
			liveRows = strings.Count(live, "\n") + 1
			sb.WriteString(live)
			sb.WriteString("\n")
		}
	}
	if m.height > 0 {
		// The draft shrinks to what the frame has left (it scrolls inside)
		// but keeps its floor; the inputChrome cap still keeps a full-height
		// draft from eating the scrollback.
		budget := min(max(1, m.height-inputChrome), max(draftFloor, m.height-frameChrome-hintRows-panelRows-liveRows))
		if budget != m.ta.MaxHeight {
			m.ta.MaxHeight = budget
			// The box height is recomputed from MaxHeight on a width or
			// value change: re-fit it now, or this frame still draws the
			// old height.
			m.ta.SetWidth(composerInnerWidth(m.width))
		}
	}
	sb.WriteString(panel)
	if quitHint {
		sb.WriteString(" " + m.th.mutedStyle(m.darkBG).Render("press ctrl+c again to quit") + "\n")
	}
	inputTop := strings.Count(sb.String(), "\n") + 1 // +1 for the composer's top border row
	sb.WriteString(renderComposer(m.ta.View(), m.width, m.th.ruleStyle(m.darkBG), m.th.accentStyle(m.darkBG)))
	sb.WriteString(m.statusLine())
	rows := strings.Count(sb.String(), "\n") + 1
	cursorY := rows - 1
	cur := m.ta.Cursor()
	if cur != nil {
		cur.Position.Y += inputTop
		cur.Position.X += 2 // "❯ "
		cursorY = cur.Position.Y
	}
	sb.WriteString(m.padForShrink(rows, cursorY))
	if m.repark {
		// Zero-width (an SGR reset): the content differs from the last flushed
		// View, so the renderer takes the flush and moves the cursor back to
		// the input, but no cell changes — nothing is drawn. Toggled per
		// scrollback print in printedMsg.
		sb.WriteString("\x1b[0m")
	}
	v := tea.NewView(sb.String())
	// The terminal's own cursor, parked in the input box: besides showing the
	// caret it pins the renderer's remembered cursor row inside the frame
	// after every render (see padForShrink).
	v.Cursor = cur
	// Ask for full key disambiguation so shift+enter is distinguishable, and
	// for alternate keys: with all keys reported as escape codes the terminal
	// sends the *unshifted* codepoint with a shift modifier, and only the
	// alternate-key form carries what the user actually typed (shift+/ is
	// Text "/" without it — a terminal is free to send the shifted codepoint
	// only when this flag is set; it must be present whenever shift is).
	v.KeyboardEnhancements = tea.KeyboardEnhancements{ReportAllKeysAsEscapeCodes: true, ReportAlternateKeys: true}
	// Focus reports tell us when to notify (see notify).
	v.ReportFocus = true
	return v
}

// panelBlock is the panel above the input — the login wizard, the picker, the
// approval prompt, the activity row or the dropdown — or "" when none is up.
// View renders it after the live region and passes the rows it may draw in
// all, so an approval's command detail (the only flexible part of a panel)
// gives way before the rows the frame has already promised the live region
// and the draft. budget < 0 means the height is not known yet (before the
// first WindowSizeMsg): the panel keeps its natural rows.
func (m *model) panelBlock(budget int) string {
	switch {
	case m.login != nil:
		return m.loginPanel() + "\n"
	case m.pick != nil:
		return m.pickerPanel() + "\n"
	case m.approval != nil:
		rows := approvalDetailRows
		if budget >= 0 {
			// The card's top/bottom borders and the question take three rows,
			// each option one; the command detail gets the exact remainder.
			rows = min(rows, max(0, budget-3-len(m.approval.options())))
		}
		return approvalPanel(m.approval, max(20, m.width), rows, m.th, m.darkBG) + "\n"
	case m.busy():
		return m.activityLine() + "\n"
	}
	if d := m.dropdown(); d != nil {
		return m.dropdownPanel(d) + "\n"
	}
	return ""
}

// tailRows keeps the last n rows of s. The live region uses it: when the whole
// of what is streaming cannot fit above the chrome, the newest rows are the
// ones worth showing.
func tailRows(s string, n int) string {
	if n <= 0 {
		return ""
	}
	lines := strings.Split(s, "\n")
	if len(lines) <= n {
		return s
	}
	return strings.Join(lines[len(lines)-n:], "\n")
}

// padForShrink returns the blank rows to append below a frame of the given
// height whose cursor sits on cursorY, and records that cursor row.
//
// Bubble Tea's inline renderer parks its cursor on the View's cursor row and
// remembers it; when a later frame is shorter it clamps that remembered row
// to the new height before moving back to the frame's top, the move falls
// short by the clamp difference, and the old frame's top rows are stranded in
// the scrollback. So a frame must never be shorter than rememberedRow+1.
//
// The remembered row is not just the previous View's row: the renderer
// coalesces Views, so when several Views arrive within a frame interval only
// the burst's last one is drawn — and while it is drawn the remembered row is
// still the one of the last frame flushed before the burst (typing "lo" over
// a tall dropdown in one batch is exactly this). A gap of guardWindow proves
// the earlier frame was flushed, so the remembered row is bounded by the
// deeper of the previous burst's last View and the deepest row in the current
// burst (mid-burst flushes can only remember rows of the burst). The
// difference is blank rows below the status bar, dropped by the settleMsg
// that follows once the remembered row is safe again.
func (m *model) padForShrink(rows, cursorY int) string {
	now := m.now()
	g := &m.guard
	if now.Sub(g.lastAt) >= guardWindow {
		// The gap flushed the previous View's frame: it is what the renderer
		// remembers now, and this View starts a new burst.
		g.prevRow = g.lastRow
		g.burstRow = cursorY
	} else {
		g.burstRow = max(g.burstRow, cursorY)
	}
	g.lastRow, g.lastAt = cursorY, now
	deepest := max(g.prevRow, g.burstRow)
	pad := deepest + 1 - rows
	if m.height > 0 {
		pad = min(pad, m.height-rows) // never taller than the screen
	}
	if pad <= 0 {
		return ""
	}
	if !m.settling && m.pipe != nil {
		m.settling = true
		pipe := m.pipe
		time.AfterFunc(2*guardWindow, func() { pipe.send(settleMsg{}) })
	}
	return strings.Repeat("\n", pad)
}

// activityLine is the live progress row of a run: spinner, what the agent is
// doing (tool name, thinking, or just working), elapsed time and the
// interrupt key.
func (m *model) activityLine() string {
	what, hint := "working", "esc to interrupt"
	switch {
	case m.compacting:
		what, hint = "compacting", "esc to cancel"
	case m.shellBusy && !m.running:
		what = "$ " + clampCells(Sanitize(firstLineOf(m.shellText)), max(10, m.width-40))
	case m.toolBusy != "":
		what = Sanitize(m.toolBusy)
		if m.toolArg != "" {
			what += " " + clampCells(m.toolArg, max(10, m.width-50))
		}
	case m.thinking.Len() > 0 && m.live.Len() == 0:
		what = "thinking"
	}
	parts := []string{fmtElapsed(m.now().Sub(m.runStart))}
	if m.running {
		if n := m.runChars / 4; n > 0 {
			parts = append(parts, "↓"+FmtTokens(n)+" tok")
		}
		if m.agent != nil {
			if q := m.agent.PendingSteering(); q > 0 {
				parts = append(parts, fmt.Sprintf("%d queued", q))
			}
		}
	}
	parts = append(parts, hint)
	spinner := m.th.accentStyle(m.darkBG).Render(spinFrames[m.spin%len(spinFrames)])
	return spinner + " " + bold.Render(what+"…") + " " + m.th.mutedStyle(m.darkBG).Render(strings.Join(parts, " · "))
}

// fmtElapsed renders a run duration: 7s · 1m 05s · 1h 02m.
func fmtElapsed(d time.Duration) string {
	s := int(d.Seconds())
	switch {
	case s < 60:
		return fmt.Sprintf("%ds", s)
	case s < 3600:
		return fmt.Sprintf("%dm %02ds", s/60, s%60)
	}
	return fmt.Sprintf("%dh %02dm", s/3600, s%3600/60)
}

// fmtThinkDuration renders a thinking block's duration for its item line:
// sub-second blocks read "<1s", and a zero duration (the block was not
// accumulated from deltas) is omitted entirely.
func fmtThinkDuration(d time.Duration) string {
	switch {
	case d <= 0:
		return ""
	case d < time.Second:
		return "<1s"
	}
	return fmtElapsed(d)
}

// statusLine renders the two-line bar; the permission-mode badge opens
// line 2, just before the model (a safety state that must never be
// missed) and is never dropped — the rest gets the remaining width. Both
// lines render as styled segments (role → color per theme, task 10): the
// plain text is unchanged.
func (m *model) statusLine() string {
	w := max(20, m.width)
	// Badge segments lead line 2, before the model: the permission state,
	// its ever-visible placement (Task 8, moved to line 2) preserved. One
	// badge per state — plan rides only on default, so no split.
	var badges []segment
	if m.agent != nil {
		mode, plan := m.agent.Mode(), m.agent.Status().Plan
		badges = append(badges, segment{text: badgeText(mode, plan), role: roleMode, drop: 0, badgeMode: mode, badgePlan: plan})
	}
	extra := 0
	for _, b := range badges {
		// The badge plus its leading " · " separator.
		extra += lipgloss.Width(" · ") + lipgloss.Width(b.text)
	}
	// Only line 2 carries the badge: line 1 keeps the full width.
	l1, _ := RenderStatus(m.status, w)
	_, l2 := RenderStatus(m.status, max(13, w-extra))
	if len(badges) > 0 {
		l2 = append(badges, l2...)
	}
	return m.th.styleLine(l1, m.darkBG, pressureOK) + "\n" +
		m.th.styleLine(l2, m.darkBG, m.status.pressure())
}

// badgeText is the plain badge text for one status-bar badge: a single
// Title-Case word per state (Ask · Auto · Yolo · Plan) — the same words the
// /mode notice and the picker use, capitalised. Plan is its own badge — it
// rides only on the ask mode, so there is no combined form.
func badgeText(mode agent.PermMode, plan bool) string {
	return modeBadgeText(mode, plan)
}

// rule is the full-width rule that frames the input area — above it and
// between it and the status bar — in the welcome badge's accent orange (§3.5).
func (m *model) rule() string {
	return m.th.ruleStyle(m.darkBG).Render(strings.Repeat("─", max(20, m.width))) + "\n"
}

func firstLineOf(s string) string { l, _, _ := strings.Cut(s, "\n"); return l }

// supportedEfforts lists a model's supported effort levels for /effort.
func supportedEfforts(mo provider.Model) string {
	if mo.ThinkingMode == "none" || len(mo.ThinkingLevelMap) == 0 {
		return "none"
	}
	var out []string
	for _, e := range llm.Efforts {
		if _, ok := mo.ThinkingLevelMap[e]; ok {
			out = append(out, string(e))
		}
	}
	return strings.Join(out, " ")
}

// Run creates the program in inline mode and runs it until quit.
func Run(ctx context.Context, o AppOptions) error {
	var p *tea.Program
	// p is captured by the closures below. Events are delivered through a
	// FIFO pipe so an emit from inside Update (a slash command switching
	// the mode, /clear restarting the session) can never block the event loop on
	// Program.Send (bridge.go); the pipe buffers events emitted before the
	// program exists (agent.Start warnings, Resume's Resumed line). The
	// asker is called from the agent's run goroutine only, where a direct
	// blocking send is correct.
	pipe := newEventPipe()
	o.Start.Emit = pipe.emit
	o.Start.Ask = newAsker(func(msg tea.Msg) { p.Send(msg) })
	// The display-only codemode trace is an interactive-session feature: /clear
	// and /resume inherit the flag through m.start, and no other front end sets
	// it.
	o.Start.CaptureCodemodeDisplay = true
	var a *agent.Agent
	var err error
	switch {
	case o.ResumePath != "":
		a, err = agent.Resume(o.Start, o.ResumePath)
	case o.Start.Config.Model == "":
		// Setup mode (§3.5): no model configured, so no session can start —
		// the TUI opens with the red no-provider notice instead, and /login
		// + /model build the first session in place.
	default:
		a, err = agent.Start(o.Start)
	}
	if err != nil {
		close(pipe.stop)
		return err
	}
	if o.ResumePath != "" {
		// The session's own workdir (not the invoking cwd) drives the status
		// bar, `!` commands and the branch lookup.
		o.Start.Workdir = a.Workdir()
	}
	m := newModel(o, a)
	m.pipe = pipe
	// Known before the first print (the welcome lines go out in Init, ahead
	// of the program's own ColorProfileMsg): the same detection Bubble Tea
	// makes, so NO_COLOR and 256-color terminals hold from the first line.
	m.profile = colorprofile.Detect(os.Stdout, os.Environ())
	if w, h, err := term.GetSize(os.Stdout.Fd()); err == nil && w > 0 {
		m.width, m.height = w, h
		m.ta.MaxHeight = max(1, h-inputChrome)
		m.ta.SetWidth(composerInnerWidth(w))
	}
	m.refreshStatus()
	// main's signal context already delivers SIGINT/SIGTERM; Bubble Tea's own
	// handler would race it at shutdown (and can deadlock Program.Run).
	p = tea.NewProgram(m, tea.WithContext(ctx), tea.WithoutSignalHandler())
	pipe.start(func(msg tea.Msg) { p.Send(msg) })
	_, err = p.Run()
	// Cancel any run still going and let it record its abort before the
	// session closes (the program is done, so the model is ours alone).
	if m.cancel != nil {
		m.cancel()
	}
	m.waitRun(2 * time.Second)
	close(pipe.stop)
	if line := m.exitLine(); line != "" {
		fmt.Println(m.downsample(line)) // past the program: no renderer downsamples it
	}
	if m.agent != nil { // setup mode may end without a session ever starting
		m.agent.Close()
	}
	return runResult(ctx, err)
}

// exitLine is printed below the final frame on exit: how to come back to a
// session that holds something (empty when there is nothing to resume).
func (m *model) exitLine() string {
	// A deferred session that never got a prompt has no file to resume: its
	// id exists, the transcript does not (§8).
	if m.agent == nil || !m.sessionUsed || !m.agent.Session().Created() {
		return ""
	}
	id := m.agent.Session().ID8()
	return m.th.mutedStyle(m.darkBG).Render(fmt.Sprintf("session %s · resume with: moca --resume %s", id, id))
}

// runResult maps Program.Run's error to the caller's: a clean quit is nil;
// SIGINT/SIGTERM (the parent context) surface as cancellation so the CLI exits
// 130; a recovered panic stays an error. Bubble Tea reports all of these
// wrapped in ErrProgramKilled, so that sentinel alone says nothing.
func runResult(ctx context.Context, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, tea.ErrProgramPanic):
		return err
	case ctx.Err() != nil:
		return ctx.Err()
	}
	return err
}
