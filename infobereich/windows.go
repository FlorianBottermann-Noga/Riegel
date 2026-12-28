//go:build windows

package main

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Linienzeichen ohne Hintergrund (docs/gestaltung.md):
// dunkle Linie für eine helle Taskleiste, helle Linie für eine dunkle.
var (
	//go:embed riegel-hell.ico
	symbolHell []byte
	//go:embed riegel-dunkel.ico
	symbolDunkel []byte
	// Mit Warnpunkt: Etwas braucht Aufmerksamkeit (GET /api/hinweise).
	//go:embed riegel-warnung-hell.ico
	symbolWarnHell []byte
	//go:embed riegel-warnung-dunkel.ico
	symbolWarnDunkel []byte
)

// Dokumentierte Windows-Schnittstellen aus user32 und shell32.
var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	pGetModuleHandleW         = kernel32.NewProc("GetModuleHandleW")
	pRegisterClassExW         = user32.NewProc("RegisterClassExW")
	pCreateWindowExW          = user32.NewProc("CreateWindowExW")
	pDefWindowProcW           = user32.NewProc("DefWindowProcW")
	pDestroyWindow            = user32.NewProc("DestroyWindow")
	pGetMessageW              = user32.NewProc("GetMessageW")
	pTranslateMessage         = user32.NewProc("TranslateMessage")
	pDispatchMessageW         = user32.NewProc("DispatchMessageW")
	pPostQuitMessage          = user32.NewProc("PostQuitMessage")
	pPostMessageW             = user32.NewProc("PostMessageW")
	pRegisterWindowMessageW   = user32.NewProc("RegisterWindowMessageW")
	pSetTimer                 = user32.NewProc("SetTimer")
	pKillTimer                = user32.NewProc("KillTimer")
	pCreatePopupMenu          = user32.NewProc("CreatePopupMenu")
	pAppendMenuW              = user32.NewProc("AppendMenuW")
	pSetMenuDefaultItem       = user32.NewProc("SetMenuDefaultItem")
	pTrackPopupMenuEx         = user32.NewProc("TrackPopupMenuEx")
	pDestroyMenu              = user32.NewProc("DestroyMenu")
	pSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	pGetCursorPos             = user32.NewProc("GetCursorPos")
	pGetSystemMetrics         = user32.NewProc("GetSystemMetrics")
	pCreateIconFromResourceEx = user32.NewProc("CreateIconFromResourceEx")
	pDestroyIcon              = user32.NewProc("DestroyIcon")
	pEnumWindows              = user32.NewProc("EnumWindows")
	pGetWindowTextW           = user32.NewProc("GetWindowTextW")
	pGetClassNameW            = user32.NewProc("GetClassNameW")
	pIsWindowVisible          = user32.NewProc("IsWindowVisible")
	pIsIconic                 = user32.NewProc("IsIconic")
	pShowWindow               = user32.NewProc("ShowWindow")
	pMessageBoxW              = user32.NewProc("MessageBoxW")
	pSetDpiAwarenessContext   = user32.NewProc("SetProcessDpiAwarenessContext")
	pSetProcessDPIAware       = user32.NewProc("SetProcessDPIAware")
	pShellNotifyIconW         = shell32.NewProc("Shell_NotifyIconW")
	pShellExecuteW            = shell32.NewProc("ShellExecuteW")
)

const (
	wmDestroy       = 0x0002
	wmClose         = 0x0010
	wmSettingChange = 0x001A
	wmNull          = 0x0000
	wmContextMenu   = 0x007B
	wmDisplayChange = 0x007E
	wmTimer         = 0x0113
	wmApp           = 0x8000
	wmSymbol        = wmApp + 1 // Rückmeldungen des Symbols im Infobereich
	wmHinweise      = wmApp + 2 // Ergebnis einer Abfrage der Hinweise liegt bereit

	ninSelect           = 0x0400 // Klick auf das Symbol
	ninKeySelect        = 0x0401 // Eingabe- oder Leertaste auf dem Symbol
	ninBalloonUserClick = 0x0405 // Klick auf die Mitteilung

	nimAdd        = 0
	nimModify     = 1
	nimDelete     = 2
	nimSetVersion = 4
	nifMessage    = 0x01
	nifIcon       = 0x02
	nifTip        = 0x04
	nifInfo       = 0x10
	nifShowTip    = 0x80
	niifWarning   = 0x02
	versionVier   = 4

	mfString        = 0x0000
	tpmRightButton  = 0x0002
	tpmBottomAlign  = 0x0020
	tpmRightAlign   = 0x0008
	tpmNoNotify     = 0x0080
	tpmReturnCmd    = 0x0100
	smCxSmIcon      = 49
	smMenuDropAlign = 40
	swRestore       = 9
	swShowNormal    = 1
	mbIconWarning   = 0x30

	befehlOeffnen = 1
	befehlBeenden = 2
	timerAnzeigen = 1
	timerPruefen  = 2
	symbolID      = 1

	ersteAbfrage = 15 * time.Second
	abfrageTakt  = time.Minute
)

type punkt struct{ x, y int32 }

type nachricht struct {
	hwnd     windows.HWND
	message  uint32
	wParam   uintptr
	lParam   uintptr
	time     uint32
	pt       punkt
	lPrivate uint32
}

type fensterKlasse struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     windows.Handle
	hIcon         windows.Handle
	hCursor       windows.Handle
	hbrBackground windows.Handle
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       windows.Handle
}

// NOTIFYICONDATAW in der Fassung ab Windows Vista.
type symbolDaten struct {
	cbSize           uint32
	hWnd             windows.HWND
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            windows.Handle
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uVersion         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         windows.GUID
	hBalloonIcon     windows.Handle
}

type infobereich struct {
	opt           optionen
	hwnd          windows.HWND
	symbol        windows.Handle
	angezeigt     bool
	versuche      int
	zuletzt       time.Time
	taskleisteNeu uint32

	// Hinweise: Die Abfrage läuft nebenher, angezeigt wird im Fensterthread.
	waechter *waechter
	anzeige  anzeige
	fragt    atomic.Bool
	ergebMu  sync.Mutex
	ergebnis struct {
		zeit  time.Time
		liste []hinweis
		err   error
	}
}

var app infobereich

func main() {
	runtime.LockOSThread()
	opt, err := liesOptionen(os.Args[1:])
	if err != nil {
		melde("Riegel: " + err.Error())
		os.Exit(2)
	}
	app.opt = opt
	if opt.pruefen {
		if err := selbsttest(); err != nil {
			fmt.Fprintln(os.Stderr, "Riegel im Infobereich:", err)
			os.Exit(1)
		}
		fmt.Fprintln(os.Stderr, "Riegel im Infobereich: Selbsttest bestanden")
		return
	}
	scharfeAnzeige()
	// Je Anmeldung nur ein Symbol. Ein zweiter Start (Startmenü) öffnet nur das Fenster.
	name, _ := windows.UTF16PtrFromString(`Local\Riegel.Infobereich`)
	sperre, err := windows.CreateMutex(nil, false, name)
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		if !opt.hintergrund {
			app.oeffne()
		}
		return
	}
	if err != nil {
		melde("Riegel konnte nicht starten: " + err.Error())
		os.Exit(1)
	}
	defer windows.CloseHandle(sperre)
	if err := app.lauf(); err != nil {
		melde("Riegel kann sich nicht im Infobereich zeigen: " + err.Error())
		os.Exit(1)
	}
}

func (a *infobereich) lauf() error {
	if err := a.erzeugeFenster(); err != nil {
		return err
	}
	a.waechter = neuerWaechter(time.Now())
	a.anzeige = anzeige{tip: "Riegel"}
	a.zeigeSymbol()
	pSetTimer.Call(uintptr(a.hwnd), timerPruefen, uintptr(ersteAbfrage/time.Millisecond), 0)
	if !a.opt.hintergrund {
		a.oeffne()
	}
	var m nachricht
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return nil
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

var fensterRueckruf = windows.NewCallback(func(hwnd windows.HWND, msg uint32, wParam, lParam uintptr) uintptr {
	return app.verarbeite(hwnd, msg, wParam, lParam)
})

func (a *infobereich) erzeugeFenster() error {
	instanz, _, _ := pGetModuleHandleW.Call(0)
	klasse, _ := windows.UTF16PtrFromString("RiegelInfobereich")
	titel, _ := windows.UTF16PtrFromString("Riegel")
	k := fensterKlasse{lpfnWndProc: fensterRueckruf, hInstance: windows.Handle(instanz), lpszClassName: klasse}
	k.cbSize = uint32(unsafe.Sizeof(k))
	if r, _, err := pRegisterClassExW.Call(uintptr(unsafe.Pointer(&k))); r == 0 {
		return fmt.Errorf("Fensterklasse: %w", err)
	}
	taskleiste, _ := windows.UTF16PtrFromString("TaskbarCreated")
	r, _, _ := pRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(taskleiste)))
	a.taskleisteNeu = uint32(r)
	// Ein unsichtbares, normales Fenster: Nur solche erhalten „TaskbarCreated“ und
	// Änderungen von Design und Anzeige.
	h, _, err := pCreateWindowExW.Call(0, uintptr(unsafe.Pointer(klasse)), uintptr(unsafe.Pointer(titel)),
		0, 0, 0, 0, 0, 0, 0, instanz, 0)
	if h == 0 {
		return fmt.Errorf("Fenster: %w", err)
	}
	a.hwnd = windows.HWND(h)
	return nil
}

func (a *infobereich) verarbeite(hwnd windows.HWND, msg uint32, wParam, lParam uintptr) uintptr {
	switch {
	case msg == wmSymbol:
		switch uint32(lParam & 0xFFFF) {
		case ninSelect, ninKeySelect:
			a.oeffne()
		case ninBalloonUserClick:
			a.oeffneSeite(a.anzeige.ziel)
		case wmContextMenu:
			a.menue(int32(int16(wParam&0xFFFF)), int32(int16((wParam>>16)&0xFFFF)))
		}
		return 0
	case msg == a.taskleisteNeu && msg != 0:
		// Explorer wurde neu gestartet: Symbol neu anmelden.
		a.angezeigt = false
		a.zeigeSymbol()
		return 0
	case msg == wmSettingChange || msg == wmDisplayChange:
		a.erneuereSymbol()
	case msg == wmTimer && wParam == timerAnzeigen:
		a.zeigeSymbol()
		return 0
	case msg == wmTimer && wParam == timerPruefen:
		pSetTimer.Call(uintptr(a.hwnd), timerPruefen, uintptr(abfrageTakt/time.Millisecond), 0)
		a.frageNach()
		return 0
	case msg == wmHinweise:
		a.wendeHinweiseAn()
		return 0
	case msg == wmDestroy:
		a.entferneSymbol()
		pPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(uintptr(hwnd), uintptr(msg), wParam, lParam)
	return r
}

func (a *infobereich) daten() symbolDaten {
	d := symbolDaten{hWnd: a.hwnd, uID: symbolID}
	d.cbSize = uint32(unsafe.Sizeof(d))
	return d
}

// zeigeSymbol meldet das Symbol an. Direkt nach der Anmeldung ist die Taskleiste manchmal
// noch nicht bereit; dann versucht es Riegel eine Minute lang alle zwei Sekunden erneut.
func (a *infobereich) zeigeSymbol() {
	if a.angezeigt {
		return
	}
	if a.symbol == 0 {
		a.symbol, _ = ladeSymbol(passendesSymbol(a.anzeige.warnung), symbolGroesse())
	}
	d := a.daten()
	d.uFlags = nifMessage | nifIcon | nifTip | nifShowTip
	d.uCallbackMessage = wmSymbol
	d.hIcon = a.symbol
	setzeText(d.szTip[:], a.anzeige.tip)
	if r, _, _ := pShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&d))); r == 0 {
		a.versuche++
		if a.versuche <= 30 {
			pSetTimer.Call(uintptr(a.hwnd), timerAnzeigen, 2000, 0)
		}
		return
	}
	pKillTimer.Call(uintptr(a.hwnd), timerAnzeigen)
	a.angezeigt, a.versuche = true, 0
	d.uVersion = versionVier
	pShellNotifyIconW.Call(nimSetVersion, uintptr(unsafe.Pointer(&d)))
}

// erneuereSymbol folgt einem Wechsel zwischen hellem und dunklem Design, der Skalierung oder
// dem Warnpunkt.
func (a *infobereich) erneuereSymbol() {
	neu, err := ladeSymbol(passendesSymbol(a.anzeige.warnung), symbolGroesse())
	if err != nil {
		return
	}
	alt := a.symbol
	a.symbol = neu
	if a.angezeigt {
		d := a.daten()
		d.uFlags = nifIcon
		d.hIcon = neu
		pShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&d)))
	}
	if alt != 0 {
		pDestroyIcon.Call(uintptr(alt))
	}
}

func (a *infobereich) entferneSymbol() {
	if a.angezeigt {
		d := a.daten()
		pShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&d)))
		a.angezeigt = false
	}
}

func (a *infobereich) menue(x, y int32) {
	m, _, _ := pCreatePopupMenu.Call()
	if m == 0 {
		return
	}
	defer pDestroyMenu.Call(m)
	for _, e := range []struct {
		id   uintptr
		text string
	}{{befehlOeffnen, "Riegel öffnen"}, {befehlBeenden, "Riegel beenden"}} {
		t, _ := windows.UTF16PtrFromString(e.text)
		pAppendMenuW.Call(m, mfString, e.id, uintptr(unsafe.Pointer(t)))
	}
	pSetMenuDefaultItem.Call(m, befehlOeffnen, 0)
	if x == 0 && y == 0 {
		var p punkt
		pGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
		x, y = p.x, p.y
	}
	flags := uintptr(tpmReturnCmd | tpmNoNotify | tpmRightButton | tpmBottomAlign)
	if r, _, _ := pGetSystemMetrics.Call(smMenuDropAlign); r != 0 {
		flags |= tpmRightAlign
	}
	// Ohne Vordergrund schließt sich das Menü nicht, wenn man daneben klickt.
	pSetForegroundWindow.Call(uintptr(a.hwnd))
	befehl, _, _ := pTrackPopupMenuEx.Call(m, flags, uintptr(x), uintptr(y), uintptr(a.hwnd), 0)
	pPostMessageW.Call(uintptr(a.hwnd), wmNull, 0, 0)
	switch befehl {
	case befehlOeffnen:
		a.oeffne()
	case befehlBeenden:
		// Nur das Symbol geht. Die Dienste und damit der Schutz laufen weiter.
		pDestroyWindow.Call(uintptr(a.hwnd))
	}
}

// frageNach holt die Hinweise im Hintergrund, damit Menü und Klicks nie warten.
func (a *infobereich) frageNach() {
	if a.fragt.Swap(true) {
		return
	}
	go func() {
		defer a.fragt.Store(false)
		liste, err := holeHinweise(a.opt.web)
		a.ergebMu.Lock()
		a.ergebnis.zeit, a.ergebnis.liste, a.ergebnis.err = time.Now(), liste, err
		a.ergebMu.Unlock()
		pPostMessageW.Call(uintptr(a.hwnd), wmHinweise, 0, 0)
	}()
}

// wendeHinweiseAn zeigt das Ergebnis: Warnpunkt, Tooltip und bei Neuem eine Mitteilung.
func (a *infobereich) wendeHinweiseAn() {
	a.ergebMu.Lock()
	e := a.ergebnis
	a.ergebMu.Unlock()
	neu, meldung := a.waechter.abfrage(e.zeit, e.liste, e.err)
	alt := a.anzeige
	a.anzeige = neu
	if neu.warnung != alt.warnung {
		a.erneuereSymbol()
	}
	if !a.angezeigt {
		return
	}
	if neu.tip != alt.tip {
		d := a.daten()
		d.uFlags = nifTip | nifShowTip
		setzeText(d.szTip[:], neu.tip)
		pShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&d)))
	}
	if meldung != "" {
		d := a.daten()
		d.uFlags = nifInfo
		d.dwInfoFlags = niifWarning
		setzeText(d.szInfoTitle[:], "Riegel braucht deine Aufmerksamkeit")
		setzeText(d.szInfo[:], meldung)
		pShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&d)))
	}
}

// setzeText schreibt einen Text samt Endzeichen in ein Feld fester Länge und kürzt ihn dabei.
func setzeText(feld []uint16, text string) {
	t, _ := windows.UTF16FromString(text)
	if len(t) > len(feld) {
		t = append(t[:len(feld)-1], 0)
	}
	clear(feld)
	copy(feld, t)
}

func (a *infobereich) oeffne() { a.oeffneSeite("") }

// oeffneSeite holt ein offenes Riegel-Fenster nach vorn oder öffnet die Oberfläche als eigenes
// Fenster in Edge oder Chrome, sonst im Standardbrowser; mit Ziel gleich auf dieser Seite.
func (a *infobereich) oeffneSeite(ziel string) {
	if time.Since(a.zuletzt) < 1500*time.Millisecond {
		return // Doppelklick oder doppelte Tastenmeldung: nur ein Fenster
	}
	a.zuletzt = time.Now()
	if holeNachVorn() {
		return
	}
	adresse := "http://" + a.opt.web + "/"
	if ziel != "" {
		adresse += "#/" + ziel
	}
	for _, browser := range []string{"msedge.exe", "chrome.exe"} {
		if pfad := programmPfad(browser); pfad != "" {
			if exec.Command(pfad, "--app="+adresse).Start() == nil {
				return
			}
		}
	}
	verb, _ := windows.UTF16PtrFromString("open")
	url, _ := windows.UTF16PtrFromString(adresse)
	pShellExecuteW.Call(uintptr(a.hwnd), uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(url)), 0, 0, swShowNormal)
}

// programmPfad liest den Ort eines Browsers aus „App Paths“, wie ihn Windows für den
// Ausführen-Dialog nutzt.
func programmPfad(name string) string {
	for _, wurzel := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		k, err := registry.OpenKey(wurzel, `Software\Microsoft\Windows\CurrentVersion\App Paths\`+name, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		pfad, _, err := k.GetStringValue("")
		k.Close()
		if err != nil || pfad == "" {
			continue
		}
		pfad = filepath.Clean(trimAnfuehrung(pfad))
		if s, err := os.Stat(pfad); err == nil && !s.IsDir() {
			return pfad
		}
	}
	return ""
}

func trimAnfuehrung(s string) string {
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return s[1 : len(s)-1]
	}
	return s
}

var gefundenesFenster windows.HWND

var fensterSuche = windows.NewCallback(func(h windows.HWND, _ uintptr) uintptr {
	if r, _, _ := pIsWindowVisible.Call(uintptr(h)); r == 0 {
		return 1
	}
	if fensterText(pGetClassNameW, h) != "Chrome_WidgetWin_1" || !istRiegelTitel(fensterText(pGetWindowTextW, h)) {
		return 1
	}
	gefundenesFenster = h
	return 0
})

func fensterText(p *windows.LazyProc, h windows.HWND) string {
	var puffer [256]uint16
	n, _, _ := p.Call(uintptr(h), uintptr(unsafe.Pointer(&puffer[0])), uintptr(len(puffer)))
	return windows.UTF16ToString(puffer[:n])
}

func holeNachVorn() bool {
	gefundenesFenster = 0
	pEnumWindows.Call(fensterSuche, 0)
	h := gefundenesFenster
	if h == 0 {
		return false
	}
	if r, _, _ := pIsIconic.Call(uintptr(h)); r != 0 {
		pShowWindow.Call(uintptr(h), swRestore)
	}
	pSetForegroundWindow.Call(uintptr(h))
	return true
}

// passendesSymbol wählt die Linienfarbe nach dem Design der Taskleiste, mit oder ohne Warnpunkt.
func passendesSymbol(warnung bool) []byte {
	hell := false
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err == nil {
		defer k.Close()
		if v, _, err := k.GetIntegerValue("SystemUsesLightTheme"); err == nil && v == 1 {
			hell = true
		}
	}
	switch {
	case hell && warnung:
		return symbolWarnHell
	case hell:
		return symbolHell
	case warnung:
		return symbolWarnDunkel
	}
	return symbolDunkel
}

func symbolGroesse() int {
	r, _, _ := pGetSystemMetrics.Call(smCxSmIcon)
	if r < 16 {
		return 16
	}
	return int(r)
}

func ladeSymbol(ico []byte, groesse int) (windows.Handle, error) {
	bild, err := waehleBild(ico, groesse)
	if err != nil {
		return 0, err
	}
	h, _, e := pCreateIconFromResourceEx.Call(uintptr(unsafe.Pointer(&bild[0])), uintptr(len(bild)), 1, 0x00030000,
		uintptr(groesse), uintptr(groesse), 0)
	if h == 0 {
		return 0, fmt.Errorf("Symbol %d px: %w", groesse, e)
	}
	return windows.Handle(h), nil
}

// scharfeAnzeige: Symbol und Menü in der Auflösung des Bildschirms statt hochgerechnet.
func scharfeAnzeige() {
	if pSetDpiAwarenessContext.Find() == nil {
		if r, _, _ := pSetDpiAwarenessContext.Call(^uintptr(3)); r != 0 { // PER_MONITOR_AWARE_V2
			return
		}
	}
	if pSetProcessDPIAware.Find() == nil {
		pSetProcessDPIAware.Call()
	}
}

func melde(text string) {
	t, _ := windows.UTF16PtrFromString(text)
	titel, _ := windows.UTF16PtrFromString("Riegel")
	pMessageBoxW.Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(titel)), mbIconWarning)
}

// selbsttest legt Symbole, Fenster und Menü an, ohne etwas anzuzeigen (für die CI).
func selbsttest() error {
	for _, ico := range [][]byte{symbolHell, symbolDunkel, symbolWarnHell, symbolWarnDunkel} {
		for _, g := range []int{16, 20, 24, 28, 32, 40, 48, 64} {
			h, err := ladeSymbol(ico, g)
			if err != nil {
				return err
			}
			pDestroyIcon.Call(uintptr(h))
		}
	}
	if err := app.erzeugeFenster(); err != nil {
		return err
	}
	if app.taskleisteNeu == 0 {
		return errors.New("TaskbarCreated nicht registriert")
	}
	m, _, err := pCreatePopupMenu.Call()
	if m == 0 {
		return fmt.Errorf("Menü: %w", err)
	}
	pDestroyMenu.Call(m)
	pPostMessageW.Call(uintptr(app.hwnd), wmClose, 0, 0)
	var n nachricht
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&n)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&n)))
	}
	return nil
}
