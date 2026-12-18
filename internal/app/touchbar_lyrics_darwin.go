//go:build darwin

package app

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"

	"lilt/internal/qqmusic"
)

// The Touch Bar has a single system-wide surface, so lyrics are published
// through a system-modal bar owned by the process rather than by a window.
// Only private AppKit selectors can do that: the public NSWindow.touchBar API
// reaches the bar only while that window is the key window.

const (
	touchBarLyricItemID     = "lilt.lyrics"
	touchBarPlayPauseItemID = "lilt.playPause"
	touchBarNextItemID      = "lilt.next"
	touchBarTrayItemID      = "lilt.tray"
	touchBarLyricWidth      = 830.0
	touchBarButtonWidth     = 66.0
	touchBarItemHeight      = 30.0
	touchBarTick            = 120 * time.Millisecond
	// The close box setting does not survive an app switch, so the loop renews
	// it every tick. Recovery is not automatic: the bar only comes back when
	// the Control Strip icon or the menu asks for it.
)

var (
	dfrOnce          sync.Once
	dfrErr           error
	dfrCloseBox      uintptr // DFRSystemModalShowsCloseBoxWhenFrontMost
	dfrStripPresence uintptr // DFRElementSetControlStripPresenceForIdentifier

	tbLogFile *os.File
	tbDemo    bool

	tbDelegateClass objc.Class
	tbDelegate      objc.ID
	tbLabel         objc.ID
	tbPlayButton    objc.ID
	tbNextButton    objc.ID
	tbService       *touchBarLyrics
	tbPresentBar    objc.ID
)

type touchBarLyrics struct {
	a           *app
	enabled     bool
	serving     bool
	bar         objc.ID
	label       objc.ID
	visible     bool
	lastText    string
	idleSince   time.Time
	demoFrame   int
	setCount    int
	lastPlaying bool
	lastPlayBtn objc.ID
	ticks       int
	userHidden  bool
	trayItem    objc.ID
	wasActive   bool
	activeInit  bool
	stop        chan struct{}
}

func supportsTouchBarLyrics() bool {
	// Only machines with a Touch Bar expose the TouchBar server; probing keeps
	// the feature off elsewhere instead of publishing a bar nobody can see.
	return runtime.GOOS == "darwin" && touchBarAvailable()
}

func touchBarAvailable() bool {
	if os.Getenv("LILT_TOUCHBAR") == "0" {
		return false
	}
	_, err := os.Stat("/usr/libexec/TouchBarServer")
	return err == nil
}

func (a *app) syncTouchBarLyrics() {
	if !supportsTouchBarLyrics() {
		return
	}
	if a.touchBarLyrics == nil {
		a.touchBarLyrics = &touchBarLyrics{a: a, enabled: true}
	}
	a.touchBarLyrics.serve()
}

func (a *app) toggleTouchBarLyrics() {
	if !supportsTouchBarLyrics() {
		return
	}
	if a.touchBarLyrics == nil {
		a.syncTouchBarLyrics()
	}
	if a.touchBarLyrics != nil {
		a.touchBarLyrics.toggle()
	}
}

// --- AppKit / DFR bridge ------------------------------------------------

func tbLog(format string, args ...any) {
	if tbLogFile == nil {
		return
	}
	fmt.Fprintf(tbLogFile, "%s "+format+"\n", append([]any{time.Now().Format("15:04:05.000")}, args...)...)
}

func tbSel(name string) objc.SEL { return objc.RegisterName(name) }

func tbClass(name string) objc.ID { return objc.ID(objc.GetClass(name)) }

func tbMsg(id objc.ID, name string, args ...any) objc.ID {
	if id == 0 {
		return 0
	}
	return objc.Send[objc.ID](id, tbSel(name), args...)
}

func tbVoid(id objc.ID, name string, args ...any) {
	if id == 0 {
		return
	}
	_ = objc.Send[objc.ID](id, tbSel(name), args...)
}

func tbString(s string) objc.ID {
	if s == "" {
		return 0
	}
	b := make([]byte, len(s)+1)
	copy(b, s)
	out := objc.Send[objc.ID](tbClass("NSString"), tbSel("stringWithUTF8String:"),
		uintptr(unsafe.Pointer(&b[0])))
	runtime.KeepAlive(b)
	return out
}

func tbPtrString(id objc.ID) string {
	if id == 0 {
		return ""
	}
	p := objc.Send[uintptr](id, tbSel("UTF8String"))
	if p == 0 {
		return ""
	}
	base := unsafe.Pointer(p)
	var out []byte
	for i := uintptr(0); i < 4096; i++ {
		c := *(*byte)(unsafe.Add(base, i))
		if c == 0 {
			break
		}
		out = append(out, c)
	}
	return string(out)
}

func loadDFR() error {
	dfrOnce.Do(func() {
		paths := []string{
			"/System/Library/PrivateFrameworks/DFRFoundation.framework/DFRFoundation",
			"/System/Library/PrivateFrameworks/DFRFoundation.framework/Versions/A/DFRFoundation",
		}
		var handle uintptr
		for _, p := range paths {
			if h, err := purego.Dlopen(p, purego.RTLD_LAZY|purego.RTLD_GLOBAL); err == nil {
				handle = h
				break
			}
		}
		if handle == 0 {
			dfrErr = fmt.Errorf("DFRFoundation unavailable")
			return
		}
		if p, err := purego.Dlsym(handle, "DFRSystemModalShowsCloseBoxWhenFrontMost"); err == nil {
			dfrCloseBox = p
		}
		// Residency in the Control Strip is declared through this setter, not
		// by addSystemTrayItem: alone; without it the tray icon never appears.
		if p, err := purego.Dlsym(handle, "DFRElementSetControlStripPresenceForIdentifier"); err == nil {
			dfrStripPresence = p
		}
	})
	return dfrErr
}

// touchBarMakeItem is the NSTouchBarDelegate method that supplies our single
// lyric item. It runs on the main thread because AppKit calls it there.
func touchBarMakeItem(self objc.ID, cmd objc.SEL, bar objc.ID, ident objc.ID) objc.ID {
	name := tbPtrString(ident)
	tbLog("makeItem called ident=%q", name)
	switch name {
	case touchBarPlayPauseItemID:
		item, button := tbNewButton(ident, "\u25b6", []string{"sf:play.fill", "NSTouchBarPlayTemplate"}, tbSel("liltTogglePlayPause:"))
		tbPlayButton = button
		tbLog("makeItem playPause item=%#x button=%#x", item, button)
		return item
	case touchBarNextItemID:
		item, button := tbNewButton(ident, "\u23ed", []string{"sf:forward.end.fill", "sf:forward.fill", "NSTouchBarGoForwardTemplate"}, tbSel("liltNextTrack:"))
		tbNextButton = button
		tbLog("makeItem next item=%#x button=%#x", item, button)
		return item
	case touchBarLyricItemID:
		item := tbMsg(tbMsg(tbClass("NSCustomTouchBarItem"), "alloc"), "initWithIdentifier:", ident)
		label := tbNewLabel()
		tbLabel = label
		tbVoid(item, "setView:", label)
		tbLog("makeItem lyrics item=%#x label=%#x", item, label)
		return item
	}
	tbLog("makeItem: unexpected identifier %q", name)
	return 0
}

func tbRegisterDelegate() bool {
	if tbDelegate != 0 {
		return true
	}
	cls, err := objc.RegisterClass("LiltTouchBarLyrics", objc.GetClass("NSObject"), nil, nil,
		[]objc.MethodDef{
			{Cmd: tbSel("touchBar:makeItemForIdentifier:"), Fn: touchBarMakeItem},
			{Cmd: tbSel("liltTogglePlayPause:"), Fn: touchBarTogglePlayPause},
			{Cmd: tbSel("liltNextTrack:"), Fn: touchBarNextTrack},
			{Cmd: tbSel("liltPresentBar:"), Fn: touchBarPresentBar},
		})
	if err != nil {
		tbLog("RegisterClass failed: %v", err)
		return false
	}
	tbDelegateClass = cls
	tbDelegate = tbMsg(tbMsg(objc.ID(cls), "alloc"), "init")
	return tbDelegate != 0
}

// tbSetButtonIcon resolves the first available glyph for a button. Entries
// prefixed with "sf:" are SF Symbols (the real media-control shapes), plain
// entries are AppKit Touch Bar image names. Falls back to a text title.
func tbSetButtonIcon(button objc.ID, specs []string, fallbackTitle string) {
	if button == 0 {
		return
	}
	for _, spec := range specs {
		var img objc.ID
		if len(spec) > 3 && spec[:3] == "sf:" {
			name := spec[3:]
			img = tbMsg(tbClass("NSImage"), "imageWithSystemSymbolName:accessibilityDescription:",
				tbString(name), tbString(name))
		} else {
			img = tbMsg(tbClass("NSImage"), "imageNamed:", tbString(spec))
		}
		if img != 0 {
			tbVoid(button, "setImage:", img)
			tbVoid(button, "setTitle:", tbString(" "))
			tbLog("icon %q applied to button %#x", spec, button)
			return
		}
	}
	tbVoid(button, "setTitle:", tbString(fallbackTitle))
	tbLog("icon fallback %q on button %#x", fallbackTitle, button)
}

// tbNewButton builds a Touch Bar button item driving one of the actions
// registered on the delegate. Like the label it needs a concrete frame,
// otherwise the bar collapses it to zero width and shows nothing.
func tbNewButton(ident objc.ID, fallbackTitle string, imageNames []string, action objc.SEL) (item, button objc.ID) {
	item = tbMsg(tbMsg(tbClass("NSCustomTouchBarItem"), "alloc"), "initWithIdentifier:", ident)
	button = tbMsg(tbMsg(tbClass("NSButton"), "alloc"), "initWithFrame:",
		nsRect{Origin: nsPoint{X: 0, Y: 0}, Size: nsSize{W: touchBarButtonWidth, H: touchBarItemHeight}})
	if item == 0 || button == 0 {
		return 0, 0
	}
	tbSetButtonIcon(button, imageNames, fallbackTitle)
	tbVoid(button, "setBordered:", false)
	tbVoid(button, "setBezelStyle:", int64(1)) // NSBezelStyleRounded
	if font := objc.Send[objc.ID](tbClass("NSFont"), tbSel("systemFontOfSize:weight:"), 19.0, 0.0); font != 0 {
		tbVoid(button, "setFont:", font)
	}
	tbVoid(button, "setTarget:", tbDelegate)
	tbVoid(button, "setAction:", action)
	tbVoid(button, "setFrameSize:", nsSize{W: touchBarButtonWidth, H: touchBarItemHeight})
	tbVoid(item, "setView:", button)
	return item, button
}

// touchBarTogglePlayPause is the click target of the play/pause button.
func touchBarTogglePlayPause(self objc.ID, cmd objc.SEL, sender objc.ID) {
	t := tbService
	if t == nil || t.a == nil || t.a.pl == nil {
		return
	}
	t.a.pl.TogglePlay()
	t.a.redraw()
	tbLog("button: toggle play/pause")
}

// touchBarNextTrack is the click target of the next-track button.
func touchBarNextTrack(self objc.ID, cmd objc.SEL, sender objc.ID) {
	t := tbService
	if t == nil || t.a == nil || t.a.pl == nil {
		return
	}
	t.a.pl.Next()
	t.a.redraw()
	tbLog("button: next")
}

// touchBarPresentBar is the click target of the Control Strip icon: the one
// deliberate way to bring back a bar the system took away.
func touchBarPresentBar(self objc.ID, cmd objc.SEL, sender objc.ID) {
	t := tbService
	if t == nil {
		return
	}
	tbLog("button: control strip present")
	t.restore()
}

func tbNewLabel() objc.ID {
	field := tbMsg(tbClass("NSTextField"), "alloc")
	field = objc.Send[objc.ID](field, tbSel("initWithFrame:"),
		nsRect{Origin: nsPoint{X: 0, Y: 0}, Size: nsSize{W: touchBarLyricWidth, H: touchBarItemHeight}})
	if field == 0 {
		return 0
	}
	tbVoid(field, "setBezeled:", false)
	tbVoid(field, "setBordered:", false)
	tbVoid(field, "setEditable:", false)
	tbVoid(field, "setSelectable:", false)
	tbVoid(field, "setDrawsBackground:", false)
	tbVoid(field, "setAlignment:", int64(2)) // NSTextAlignmentCenter
	if font := objc.Send[objc.ID](tbClass("NSFont"), tbSel("systemFontOfSize:weight:"),
		15.0, 0.32); font != 0 { // NSFontWeightSemibold
		tbVoid(field, "setFont:", font)
	}
	if color := tbMsg(tbClass("NSColor"), "whiteColor"); color != 0 {
		tbVoid(field, "setTextColor:", color)
	}
	tbVoid(field, "setStringValue:", tbString(" "))
	// A concrete frame is required: the Touch Bar collapses a view that only
	// advertises an intrinsic content size into zero width and never draws it.
	tbVoid(field, "setFrameSize:", nsSize{W: touchBarLyricWidth, H: touchBarItemHeight})
	return field
}

func (t *touchBarLyrics) create() bool {
	if t.bar != 0 {
		return true
	}
	if err := loadDFR(); err != nil {
		tbLog("DFR: %v", err)
	}
	if !tbRegisterDelegate() {
		tbLog("delegate registration failed")
		return false
	}
	bar := tbMsg(tbMsg(tbClass("NSTouchBar"), "alloc"), "init")
	if bar == 0 {
		return false
	}
	tbVoid(bar, "setDelegate:", tbDelegate)
	list := tbMsg(tbMsg(tbClass("NSMutableArray"), "alloc"), "init")
	for _, id := range []string{touchBarPlayPauseItemID, touchBarNextItemID, touchBarLyricItemID} {
		tbVoid(list, "addObject:", tbString(id))
	}
	tbVoid(bar, "setDefaultItemIdentifiers:", list)
	t.bar = bar
	tbService = t
	tbLog("bar created")
	t.registerTray()
	return true
}

// registerTray puts a resident note icon in the Control Strip. The private tray
// methods live on NSTouchBarItem, not on NSTouchBar. Clicking the icon
// re-presents the bar, and nothing re-presents it on its own, so this icon is
// the way back after the close box or a front-app change takes it away.
func (t *touchBarLyrics) registerTray() bool {
	if t.trayItem != 0 {
		return true
	}
	ident := tbString(touchBarTrayItemID)
	item, _ := tbNewButton(ident, "\u266a", []string{"sf:music.note", "NSTouchBarMusicTemplate"}, tbSel("liltPresentBar:"))
	if item == 0 {
		tbLog("tray item build failed")
		return false
	}
	// Presence in the strip is declared separately from the tray registration;
	// without the setter the icon never shows up next to the system controls.
	if dfrStripPresence != 0 {
		purego.SyscallN(dfrStripPresence, uintptr(ident), uintptr(1))
		tbLog("strip presence set for %q", touchBarTrayItemID)
	}
	objc.Send[objc.ID](tbClass("NSTouchBarItem"), tbSel("addSystemTrayItem:"), item)
	t.trayItem = item
	tbLog("tray item registered=%#x", item)
	return true
}

func (t *touchBarLyrics) removeTray() {
	if t.trayItem == 0 {
		return
	}
	if dfrStripPresence != 0 {
		purego.SyscallN(dfrStripPresence, uintptr(tbString(touchBarTrayItemID)), uintptr(0))
	}
	objc.Send[objc.ID](tbClass("NSTouchBarItem"), tbSel("removeSystemTrayItem:"), t.trayItem)
	tbLog("tray item removed")
	t.trayItem = 0
}

// suppressCloseBox asks DFRFoundation to stop drawing the system close box.
// The setting is not sticky: it is consumed when the bar is presented and is
// forgotten across front-app changes, so the loop renews it on every tick.
func (t *touchBarLyrics) suppressCloseBox() {
	if dfrCloseBox == 0 {
		return
	}
	purego.SyscallN(dfrCloseBox, uintptr(0))
}

// present publishes the bar. force re-presents a bar that is already believed
// to be visible, which is how a bar the system dropped comes back.
func (t *touchBarLyrics) present(force bool) {
	if t.bar == 0 {
		return
	}
	if t.visible && !force {
		return
	}
	t.suppressCloseBox()
	cls := tbClass("NSTouchBar")
	// The identifier stays nil on purpose: with placement 0 a non-nil tray
	// identifier suppresses drawing entirely, so the bar is presented the way
	// it has always been verified against, and the Control Strip icon is
	// registered separately by registerTray.
	objc.Send[objc.ID](cls, tbSel("presentSystemModalTouchBar:placement:systemTrayItemIdentifier:"),
		t.bar, int64(0), objc.ID(0))
	tbPresentBar = t.bar
	t.visible = true
	tbLog("present bar=%#x label=%#x force=%v tray=%v", t.bar, t.label, force, t.trayItem != 0)
}

func (t *touchBarLyrics) dismiss() {
	if t.bar == 0 || !t.visible {
		return
	}
	cls := tbClass("NSTouchBar")
	_ = objc.Send[objc.ID](cls, tbSel("dismissSystemModalTouchBar:"), t.bar)
	t.visible = false
}

// toggle is the menu entry: it hides the bar on purpose, and brings it back
// from the strip icon or the menu.
func (t *touchBarLyrics) toggle() {
	if t.userHidden || !t.visible {
		t.userHidden = false
		t.restore()
		return
	}
	t.userHidden = true
	t.dismiss()
}

// restore brings the bar back after the system dropped it. The cached visible
// flag cannot be trusted once the close box has been used, so it is cleared
// first and the bar is presented unconditionally.
func (t *touchBarLyrics) restore() {
	t.visible = false
	t.present(true)
}

// appActive reports whether Lilt is the frontmost application. It is polled
// from the loop because coming back to Lilt is the cue to bring the lyrics
// back once the close box has thrown them away.
func tbAppActive() bool {
	cls := tbClass("NSApplication")
	if cls == 0 {
		return false
	}
	app := objc.Send[objc.ID](cls, tbSel("sharedApplication"))
	if app == 0 {
		return false
	}
	return objc.Send[bool](app, tbSel("isActive"))
}

// reviveOnActivate re-presents the bar when Lilt takes focus again. The bar is
// left alone while another app is in front and while the user hid it from the
// menu, so the close box keeps working until focus returns here.
func (t *touchBarLyrics) reviveOnActivate() {
	active := tbAppActive()
	if !t.activeInit {
		// The first sample only records the state; a launch in front must not
		// be mistaken for a return.
		t.activeInit = true
		t.wasActive = active
		return
	}
	if active && !t.wasActive && !t.userHidden {
		t.restore()
		tbLog("restored: lilt frontmost again")
	}
	t.wasActive = active
}

func (t *touchBarLyrics) setText(text string) {
	if t.label == 0 {
		t.label = tbLabel
	}
	if t.label == 0 || text == t.lastText {
		return
	}
	t.lastText = text
	tbVoid(t.label, "setStringValue:", tbString(text))
	t.setCount++
	if t.setCount <= 3 || t.setCount%100 == 0 {
		tbLog("setText #%d %q", t.setCount, text)
	}
	if got := tbPtrString(tbMsg(t.label, "stringValue")); got != text {
		tbLog("setStringValue mismatch: want %q got %q", text, got)
	}
}

// lyricLine returns the single line shown on the bar: the current lyric, or,
// when there is no lyric to sing — QQ's instrumental placeholder, an empty
// lyric, or the intro before the first line — "title - artist". The player
// owns its own locking, so this is safe from the UI thread.
func (t *touchBarLyrics) lyricLine() (text string, playing bool) {
	pl := t.a.pl
	if pl == nil {
		return "", false
	}
	lines, loaded := pl.Lyrics()
	playing = pl.Playing()
	// Instrumental tracks keep only QQ's placeholder and others may return no
	// lyric at all. Naming the track here keeps the bar off lyricAt's notices
	// and off the index test below, which a missing lyric would also satisfy.
	if loaded && (pl.Instrumental() || len(lines) == 0) {
		if tr := pl.Current(); tr != nil {
			return trackLine(tr), playing
		}
		return "", playing
	}
	content := lyricAt(lines, loaded, pl.Position(), false, false)
	text = content.text
	if text == "" || content.index < 0 {
		if tr := pl.Current(); tr != nil {
			text = trackLine(tr)
		}
	}
	return text, playing
}

// trackLine renders "title - artist" for a track with no lyric to show,
// joining multiple credited artists the same way the rest of the UI does.
func trackLine(tr *qqmusic.Track) string {
	title := strings.TrimSpace(tr.Name)
	names := make([]string, 0, len(tr.Artists))
	for _, ar := range tr.Artists {
		if name := strings.TrimSpace(ar.Name); name != "" {
			names = append(names, name)
		}
	}
	artist := strings.Join(names, ", ")
	switch {
	case title == "":
		return artist
	case artist == "":
		return title
	}
	return title + " - " + artist
}

func (t *touchBarLyrics) serve() {
	if t.serving {
		return
	}
	t.serving = true
	if path := os.Getenv("LILT_TOUCHBAR_LOG"); path != "" {
		if f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
			tbLogFile = f
		}
	}
	tbDemo = os.Getenv("LILT_TOUCHBAR_DEMO") == "1"
	tbLog("serve start demo=%v", tbDemo)
	t.stop = make(chan struct{})
	go t.loop(t.stop)
}

// refreshPlayButton keeps the glyph in sync with the playback state so the
// button always shows the action it will perform.
func (t *touchBarLyrics) refreshPlayButton(playing bool) {
	if tbPlayButton == 0 {
		return
	}
	// The bar may be recreated at any time, which allocates a fresh button;
	// comparing the pointer too keeps the glyph correct after a rebuild.
	if tbPlayButton == t.lastPlayBtn && playing == t.lastPlaying {
		return
	}
	t.lastPlayBtn = tbPlayButton
	t.lastPlaying = playing
	// While playing the button must offer "pause", and vice versa.
	fallback := "\u25b6"
	icons := []string{"sf:play.fill", "NSTouchBarPlayTemplate"}
	if playing {
		fallback = "\u23f8"
		icons = []string{"sf:pause.fill", "NSTouchBarPauseTemplate"}
	}
	tbSetButtonIcon(tbPlayButton, icons, fallback)
	tbLog("playPause glyph playing=%v btn=%#x", playing, tbPlayButton)
}

func (t *touchBarLyrics) loop(stop chan struct{}) {
	ticker := time.NewTicker(touchBarTick)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			mygo.RunOnMain(func() {
				if t.a.quitting {
					return
				}
				if !t.create() {
					return
				}
				var text string
				playing := false
				hasTrack := true
				if tbDemo {
					t.demoFrame++
					playing = (t.demoFrame/60)%2 == 0
					state := "已暂停"
					if playing {
						state = "播放中"
					}
					text = fmt.Sprintf("按钮自检 · 第 %d 帧 · %s", t.demoFrame, state)
				} else {
					text, playing = t.lyricLine()
					hasTrack = t.a.pl != nil && t.a.pl.Current() != nil
				}
				if !hasTrack {
					if t.visible {
						t.dismiss()
						tbLog("dismissed: no track")
					}
					return
				}
				t.refreshPlayButton(playing)
				if text == "" {
					text = " "
				}
				t.setText(text)
				t.ticks++
				// The close box setting does not survive an app switch, so it
				// is renewed every tick. Nothing re-presents the bar here: once
				// the system takes it away it stays away until Lilt comes back
				// to the front, the Control Strip icon is tapped, or the menu
				// asks for it.
				t.reviveOnActivate()
				t.suppressCloseBox()
				t.present(false)
			})
		}
	}
}

func (t *touchBarLyrics) close() {
	t.serving = false
	if t.stop != nil {
		close(t.stop)
		t.stop = nil
	}
	mygo.RunOnMain(func() {
		t.dismiss()
		t.removeTray()
		if t.bar != 0 {
			objc.Send[objc.ID](t.bar, tbSel("release"))
			t.bar = 0
		}
	})
}
