//go:build windows

// TH DiskCheck — janela nativa do Windows (Win32 + GDI), desenhada pelo próprio programa.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// ---------------------------------------------------------------- Win32

var (
	user32 = syscall.NewLazyDLL("user32.dll")
	gdi32  = syscall.NewLazyDLL("gdi32.dll")
	shell  = syscall.NewLazyDLL("shell32.dll")
	dwm    = syscall.NewLazyDLL("dwmapi.dll")

	pRegisterClassEx   = user32.NewProc("RegisterClassExW")
	pCreateWindowEx    = user32.NewProc("CreateWindowExW")
	pDefWindowProc     = user32.NewProc("DefWindowProcW")
	pGetMessage        = user32.NewProc("GetMessageW")
	pTranslateMessage  = user32.NewProc("TranslateMessage")
	pDispatchMessage   = user32.NewProc("DispatchMessageW")
	pPostQuitMessage   = user32.NewProc("PostQuitMessage")
	pShowWindow        = user32.NewProc("ShowWindow")
	pUpdateWindow      = user32.NewProc("UpdateWindow")
	pInvalidateRect    = user32.NewProc("InvalidateRect")
	pBeginPaint        = user32.NewProc("BeginPaint")
	pEndPaint          = user32.NewProc("EndPaint")
	pGetClientRect     = user32.NewProc("GetClientRect")
	pSetTimer          = user32.NewProc("SetTimer")
	pLoadCursor        = user32.NewProc("LoadCursorW")
	pSetCursor         = user32.NewProc("SetCursor")
	pMessageBox        = user32.NewProc("MessageBoxW")
	pFillRect          = user32.NewProc("FillRect")
	pDrawText          = user32.NewProc("DrawTextW")
	pGetDpiForWindow   = user32.NewProc("GetDpiForWindow")
	pSetDpiAwareness   = user32.NewProc("SetProcessDpiAwarenessContext")
	pSetProcessDPIAwr  = user32.NewProc("SetProcessDPIAware")
	pSetWindowPos      = user32.NewProc("SetWindowPos")
	pDestroyWindow     = user32.NewProc("DestroyWindow")
	pGetSystemMetrics  = user32.NewProc("GetSystemMetrics")
	pSendMessage       = user32.NewProc("SendMessageW")
	pCreateIconIndirec = user32.NewProc("CreateIconIndirect")
	pGetDC             = user32.NewProc("GetDC")
	pReleaseDC         = user32.NewProc("ReleaseDC")
	pScreenToClient    = user32.NewProc("ScreenToClient")
	pGetCursorPos      = user32.NewProc("GetCursorPos")

	pCreateCompatibleDC  = gdi32.NewProc("CreateCompatibleDC")
	pCreateCompatibleBmp = gdi32.NewProc("CreateCompatibleBitmap")
	pCreateBitmap        = gdi32.NewProc("CreateBitmap")
	pSelectObject        = gdi32.NewProc("SelectObject")
	pBitBlt              = gdi32.NewProc("BitBlt")
	pDeleteObject        = gdi32.NewProc("DeleteObject")
	pDeleteDC            = gdi32.NewProc("DeleteDC")
	pCreateSolidBrush    = gdi32.NewProc("CreateSolidBrush")
	pCreatePen           = gdi32.NewProc("CreatePen")
	pCreateFont          = gdi32.NewProc("CreateFontW")
	pSetTextColor        = gdi32.NewProc("SetTextColor")
	pSetBkMode           = gdi32.NewProc("SetBkMode")
	pRoundRect           = gdi32.NewProc("RoundRect")
	pMoveToEx            = gdi32.NewProc("MoveToEx")
	pLineTo              = gdi32.NewProc("LineTo")
	pArc                 = gdi32.NewProc("Arc")
	pGetStockObject      = gdi32.NewProc("GetStockObject")

	pSHGetFolderPath   = shell.NewProc("SHGetFolderPathW")
	pDwmSetWindowAttr  = dwm.NewProc("DwmSetWindowAttribute")
)

const (
	wmDestroy       = 0x0002
	wmSize          = 0x0005
	wmPaint         = 0x000F
	wmClose         = 0x0010
	wmEraseBkgnd    = 0x0014
	wmSetCursor     = 0x0020
	wmGetMinMaxInfo = 0x0024
	wmSetIcon       = 0x0080
	wmTimer         = 0x0113
	wmMouseMove     = 0x0200
	wmLButtonDown   = 0x0201
	wmMouseWheel    = 0x020A
	wmDpiChanged    = 0x02E0
	wmApp           = 0x8000

	dtCenter     = 0x1
	dtRight      = 0x2
	dtVCenter    = 0x4
	dtWordBreak  = 0x10
	dtSingleLine = 0x20
	dtCalcRect   = 0x400
	dtNoPrefix   = 0x800
	dtEllipsis   = 0x8000

	mbOKCancel = 0x1
	mbYesNo    = 0x4
	mbIconErr  = 0x10
	mbIconQ    = 0x20
	mbIconWarn = 0x30
	mbIconInfo = 0x40
)

type rect struct{ L, T, R, B int32 }
type point struct{ X, Y int32 }
type msgT struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
	Priv    uint32
}
type paintStruct struct {
	Hdc       uintptr
	Erase     int32
	RcPaint   rect
	Restore   int32
	IncUpdate int32
	Reserved  [32]byte
}
type wndClassEx struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}
type minMaxInfo struct{ Reserved, MaxSize, MaxPos, MinTrack, MaxTrack point }
type iconInfo struct {
	FIcon    int32
	XHot     uint32
	YHot     uint32
	HbmMask  uintptr
	HbmColor uintptr
}

func u16(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }
func rgb(r, g, b uint32) uint32 { return r | g<<8 | b<<16 }

// ---------------------------------------------------------------- tema

var (
	cBg     = rgb(0x1b, 0x1f, 0x25)
	cSide   = rgb(0x1f, 0x23, 0x2a)
	cPanel  = rgb(0x22, 0x27, 0x2e)
	cLine   = rgb(0x32, 0x38, 0x43)
	cCell   = rgb(0x2d, 0x33, 0x3c)
	cInk    = rgb(0xe9, 0xec, 0xef)
	cMute   = rgb(0x97, 0xa0, 0xad)
	cSilver = rgb(0xc9, 0xce, 0xd6)
	cRed    = rgb(0xd7, 0x26, 0x3d)
	cRedHov = rgb(0xe6, 0x39, 0x50)
	cOK     = rgb(0x3f, 0xbf, 0x7f)
	cWarn   = rgb(0xe8, 0xa3, 0x3d)
	cSel    = rgb(0x2a, 0x23, 0x28)
	cDark   = rgb(0x1b, 0x1f, 0x25)
)

// ---------------------------------------------------------------- estado

type region struct {
	r   rect
	act func()
}

var g struct {
	hwnd     uintptr
	dpi      int
	scroll   int
	contentH int
	viewH    int
	regions  []region
	hover    int
	mx, my   int

	mu       sync.Mutex
	drives   []DriveInfo
	loading  bool
	sel      string
	mode     string
	limitGB  float64
	delAfter bool
	errMsg   string
	closing  bool
	lastKey  string
	wasRun   bool

	fonts   map[string]uintptr
	brushes map[uint32]uintptr
	pens    map[[2]uint32]uintptr
	cursorH uintptr
	cursorA uintptr
}

func S(v int) int { return v * g.dpi / 96 }

// ---------------------------------------------------------------- main

func init() { runtime.LockOSThread() } // a janela precisa ficar sempre na mesma thread

func main() {
	if pSetDpiAwareness.Find() == nil {
		pSetDpiAwareness.Call(^uintptr(3)) // PER_MONITOR_AWARE_V2
	} else if pSetProcessDPIAwr.Find() == nil {
		pSetProcessDPIAwr.Call()
	}
	g.mode, g.delAfter, g.dpi, g.hover = "full", true, 96, -1
	g.fonts, g.brushes, g.pens = map[string]uintptr{}, map[uint32]uintptr{}, map[[2]uint32]uintptr{}
	g.cursorA, _, _ = pLoadCursor.Call(0, 32512)
	g.cursorH, _, _ = pLoadCursor.Call(0, 32649)

	inst, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetModuleHandleW").Call(0)
	cls := u16("THDiskCheckWnd")
	wc := wndClassEx{
		Size: uint32(unsafe.Sizeof(wndClassEx{})), Style: 0x3, // CS_HREDRAW|CS_VREDRAW
		WndProc: syscall.NewCallback(wndProc), Instance: inst, Cursor: g.cursorA, ClassName: cls,
	}
	pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc)))
	hwnd, _, _ := pCreateWindowEx.Call(0, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(u16("TH DiskCheck"))),
		0x00CF0000, 0x80000000, 0x80000000, 1200, 860, 0, 0, inst, 0)
	if hwnd == 0 {
		return
	}
	g.hwnd = hwnd
	if pGetDpiForWindow.Find() == nil {
		d, _, _ := pGetDpiForWindow.Call(hwnd)
		if d > 0 {
			g.dpi = int(d)
		}
	}
	dark := int32(1)
	if pDwmSetWindowAttr.Find() == nil {
		pDwmSetWindowAttr.Call(hwnd, 20, uintptr(unsafe.Pointer(&dark)), 4) // barra de título escura
	}
	w, h := S(1240), S(880)
	sw, _, _ := pGetSystemMetrics.Call(0)
	sh, _, _ := pGetSystemMetrics.Call(1)
	if int(sh) < h+S(40) {
		h = int(sh) - S(60)
	}
	if int(sw) < w {
		w = int(sw) - S(20)
	}
	pSetWindowPos.Call(hwnd, 0, uintptr((int(sw)-w)/2), uintptr(max(0, (int(sh)-h)/2-S(20))), uintptr(w), uintptr(h), 0x4)
	if ic := makeIcon(); ic != 0 {
		pSendMessage.Call(hwnd, wmSetIcon, 0, ic)
		pSendMessage.Call(hwnd, wmSetIcon, 1, ic)
	}
	pShowWindow.Call(hwnd, 1)
	pUpdateWindow.Call(hwnd)
	pSetTimer.Call(hwnd, 1, 250, 0)
	refreshDrives()

	var m msgT
	for {
		r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
	engine.Cancel()
	deadline := time.Now().Add(30 * time.Second)
	for engine.Snapshot().Running && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
}

func invalidate() { pInvalidateRect.Call(g.hwnd, 0, 0) }

func refreshDrives() {
	g.mu.Lock()
	if g.loading {
		g.mu.Unlock()
		return
	}
	g.loading = true
	g.mu.Unlock()
	invalidate()
	go func() {
		d := listDrives()
		g.mu.Lock()
		g.drives, g.loading = d, false
		found := false
		for _, x := range d {
			if x.Letter == g.sel {
				found = true
			}
		}
		if !found {
			g.sel = ""
		}
		g.mu.Unlock()
		invalidate()
	}()
}

func msgBox(text, title string, flags uintptr) int {
	r, _, _ := pMessageBox.Call(g.hwnd, uintptr(unsafe.Pointer(u16(text))), uintptr(unsafe.Pointer(u16(title))), flags)
	return int(r)
}

func wndProc(hwnd, msg, wp, lp uintptr) uintptr {
	switch msg {
	case wmPaint:
		paint(hwnd)
		return 0
	case wmEraseBkgnd:
		return 1
	case wmTimer:
		s := engine.Snapshot()
		key := ""
		if s.Result != nil {
			key = s.Result.FinishedAt + s.Result.Drive
		}
		if s.Running || s.Running != g.wasRun || key != g.lastKey {
			if g.wasRun && !s.Running {
				refreshDrives()
			}
			g.wasRun, g.lastKey = s.Running, key
			invalidate()
		}
		if g.closing && !s.Running {
			g.closing = false
			pDestroyWindow.Call(hwnd)
		}
		return 0
	case wmMouseMove:
		g.mx, g.my = int(int16(lp&0xffff)), int(int16((lp>>16)&0xffff))
		h := hitTest(g.mx, g.my)
		if h != g.hover {
			g.hover = h
			invalidate()
		}
		return 0
	case wmSetCursor:
		if lp&0xffff == 1 { // HTCLIENT
			if g.hover >= 0 {
				pSetCursor.Call(g.cursorH)
			} else {
				pSetCursor.Call(g.cursorA)
			}
			return 1
		}
	case wmLButtonDown:
		x, y := int(int16(lp&0xffff)), int(int16((lp>>16)&0xffff))
		if i := hitTest(x, y); i >= 0 {
			act := g.regions[i].act
			act()
			invalidate()
		}
		return 0
	case wmMouseWheel:
		delta := int(int16((wp >> 16) & 0xffff))
		g.scroll -= delta * S(60) / 120
		clampScroll()
		invalidate()
		return 0
	case wmSize:
		clampScroll()
		invalidate()
		return 0
	case wmGetMinMaxInfo:
		mm := (*minMaxInfo)(ptrOf(lp))
		mm.MinTrack = point{int32(S(900)), int32(S(600))}
		return 0
	case wmDpiChanged:
		g.dpi = int(wp & 0xffff)
		for k, f := range g.fonts {
			pDeleteObject.Call(f)
			delete(g.fonts, k)
		}
		r := (*rect)(ptrOf(lp))
		pSetWindowPos.Call(hwnd, 0, uintptr(r.L), uintptr(r.T), uintptr(r.R-r.L), uintptr(r.B-r.T), 0x4)
		invalidate()
		return 0
	case wmApp:
		invalidate()
		return 0
	case wmClose:
		if engine.Snapshot().Running {
			if msgBox("Há um teste em andamento. Cancelar o teste e sair?", "TH DiskCheck", mbYesNo|mbIconWarn) != 6 {
				return 0
			}
			engine.Cancel()
			g.closing = true
			return 0
		}
		pDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		pPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := pDefWindowProc.Call(hwnd, msg, wp, lp)
	return r
}

// ptrOf converte o lParam (endereço vindo do Windows) em ponteiro.
func ptrOf(lp uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&lp)) }

func hitTest(x, y int) int {
	for i := len(g.regions) - 1; i >= 0; i-- {
		r := g.regions[i].r
		if int32(x) >= r.L && int32(x) < r.R && int32(y) >= r.T && int32(y) < r.B {
			return i
		}
	}
	return -1
}

func clampScroll() {
	maxS := g.contentH - g.viewH
	if g.scroll > maxS {
		g.scroll = maxS
	}
	if g.scroll < 0 {
		g.scroll = 0
	}
}

// ---------------------------------------------------------------- GDI helpers

type painter struct{ dc uintptr }

func font(name string, size, weight int) uintptr {
	key := fmt.Sprintf("%s|%d|%d|%d", name, size, weight, g.dpi)
	if f, ok := g.fonts[key]; ok {
		return f
	}
	f, _, _ := pCreateFont.Call(uintptr(^uint32(S(size))+1), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(u16(name))))
	g.fonts[key] = f
	return f
}

func fUI(size int) uintptr     { return font("Segoe UI", size, 400) }
func fUIB(size int) uintptr    { return font("Segoe UI Semibold", size, 600) }
func fNum(size int) uintptr    { return font("Bahnschrift SemiBold", size, 600) }
func fNumReg(size int) uintptr { return font("Bahnschrift", size, 400) }

func brush(c uint32) uintptr {
	if b, ok := g.brushes[c]; ok {
		return b
	}
	b, _, _ := pCreateSolidBrush.Call(uintptr(c))
	g.brushes[c] = b
	return b
}

func pen(c uint32, w int) uintptr {
	k := [2]uint32{c, uint32(w)}
	if p, ok := g.pens[k]; ok {
		return p
	}
	p, _, _ := pCreatePen.Call(0, uintptr(w), uintptr(c))
	g.pens[k] = p
	return p
}

func (p painter) fill(x, y, w, h int, c uint32) {
	r := rect{int32(x), int32(y), int32(x + w), int32(y + h)}
	pFillRect.Call(p.dc, uintptr(unsafe.Pointer(&r)), brush(c))
}

// round desenha retângulo arredondado; border=0xFFFFFFFF significa sem borda.
func (p painter) round(x, y, w, h, rad int, fillC, border uint32) {
	var pn uintptr
	if border == 0xFFFFFFFF {
		pn = pen(fillC, 1)
	} else {
		pn = pen(border, max(1, S(1)))
	}
	var br uintptr
	if fillC == 0xFFFFFFFF {
		br, _, _ = pGetStockObject.Call(5) // NULL_BRUSH
	} else {
		br = brush(fillC)
	}
	ob, _, _ := pSelectObject.Call(p.dc, br)
	op, _, _ := pSelectObject.Call(p.dc, pn)
	pRoundRect.Call(p.dc, uintptr(x), uintptr(y), uintptr(x+w), uintptr(y+h), uintptr(rad), uintptr(rad))
	pSelectObject.Call(p.dc, ob)
	pSelectObject.Call(p.dc, op)
}

func (p painter) line(x1, y1, x2, y2 int, c uint32, w int) {
	op, _, _ := pSelectObject.Call(p.dc, pen(c, w))
	pMoveToEx.Call(p.dc, uintptr(x1), uintptr(y1), 0)
	pLineTo.Call(p.dc, uintptr(x2), uintptr(y2))
	pSelectObject.Call(p.dc, op)
}

func (p painter) text(x, y, w, h int, s string, f uintptr, c uint32, flags uint32) {
	pSelectObject.Call(p.dc, f)
	pSetTextColor.Call(p.dc, uintptr(c))
	r := rect{int32(x), int32(y), int32(x + w), int32(y + h)}
	pDrawText.Call(p.dc, uintptr(unsafe.Pointer(u16(s))), ^uintptr(0), uintptr(unsafe.Pointer(&r)), uintptr(flags|dtNoPrefix))
}

// para calcular a altura de texto com quebra de linha
func (p painter) measure(w int, s string, f uintptr) int {
	pSelectObject.Call(p.dc, f)
	r := rect{0, 0, int32(w), 0}
	pDrawText.Call(p.dc, uintptr(unsafe.Pointer(u16(s))), ^uintptr(0), uintptr(unsafe.Pointer(&r)), uintptr(dtWordBreak|dtCalcRect|dtNoPrefix))
	return int(r.B)
}

func (p painter) textW(s string, f uintptr) int {
	pSelectObject.Call(p.dc, f)
	r := rect{0, 0, 10000, 0}
	pDrawText.Call(p.dc, uintptr(unsafe.Pointer(u16(s))), ^uintptr(0), uintptr(unsafe.Pointer(&r)), uintptr(dtSingleLine|dtCalcRect|dtNoPrefix))
	return int(r.R)
}

// para textos com quebra de linha; devolve a altura usada
func (p painter) para(x, y, w int, s string, f uintptr, c uint32) int {
	h := p.measure(w, s, f)
	p.text(x, y, w, h+2, s, f, c, dtWordBreak)
	return h
}

func addRegion(x, y, w, h int, act func()) int {
	g.regions = append(g.regions, region{rect{int32(x), int32(y), int32(x + w), int32(y + h)}, act})
	return len(g.regions) - 1
}

func hovered(idx int) bool { return idx == g.hover }

// ---------------------------------------------------------------- ícone

func makeIcon() uintptr {
	scr, _, _ := pGetDC.Call(0)
	defer pReleaseDC.Call(0, scr)
	dc, _, _ := pCreateCompatibleDC.Call(scr)
	defer pDeleteDC.Call(dc)
	const n = 64
	bmp, _, _ := pCreateCompatibleBmp.Call(scr, n, n)
	mask := make([]byte, n*n/8)
	mbmp, _, _ := pCreateBitmap.Call(n, n, 1, 1, uintptr(unsafe.Pointer(&mask[0])))
	old, _, _ := pSelectObject.Call(dc, bmp)
	saved := g.dpi
	g.dpi = 96
	p := painter{dc}
	p.fill(0, 0, n, n, cDark)
	op, _, _ := pSelectObject.Call(dc, pen(cRed, 5))
	pArc.Call(dc, 6, 6, n-6, n-6, n-10, n-12, 10, n-12)
	pSelectObject.Call(dc, op)
	pSetBkMode.Call(dc, 1)
	p.text(0, 14, n, 36, "TH", font("Bahnschrift SemiBold", 28, 700), cSilver, dtCenter|dtSingleLine|dtVCenter)
	g.dpi = saved
	pSelectObject.Call(dc, old)
	ii := iconInfo{FIcon: 1, HbmMask: mbmp, HbmColor: bmp}
	ic, _, _ := pCreateIconIndirec.Call(uintptr(unsafe.Pointer(&ii)))
	return ic
}

// ---------------------------------------------------------------- desenho

var explains = map[string]string{
	"full":   "Grava dados de teste em todo o espaço livre e lê tudo de volta. É o único jeito de provar a capacidade real. Seus arquivos continuam onde estão.",
	"speed":  "Grava e lê 1 GB sem o cache do Windows para medir a velocidade real da unidade. Leva poucos minutos.",
	"verify": "Confere arquivos de teste que ficaram de um teste anterior. Use depois de remover e reconectar a unidade.",
}

const helpText = "Pen drives e cartões falsificados são programados para mostrar uma capacidade maior que a real (por exemplo, dizem ter 128 GB mas só têm 8 GB). Ao passar do limite real, eles gravam por cima dos dados antigos sem avisar, e os arquivos se perdem.\n\n" +
	"O teste de capacidade enche o espaço livre com dados que são diferentes em cada posição do disco e depois lê tudo de volta. Se algum trecho voltar diferente ou sumir, a unidade é falsa ou está com defeito. A leitura e a gravação são feitas sem o cache do Windows, então o resultado vem da própria unidade.\n\n" +
	"Seus arquivos não são apagados: o teste só usa o espaço livre, dentro da pasta THDiskCheck. Em pen drives lentos, testar 64 GB pode levar várias horas.\n\n" +
	"Para o resultado mais confiável: desmarque \"Apagar os arquivos de teste\", rode o teste, remova a unidade com segurança, conecte de novo e use \"Verificar arquivos de teste\"."

func paint(hwnd uintptr) {
	var ps paintStruct
	hdc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	var cr rect
	pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&cr)))
	W, H := int(cr.R), int(cr.B)
	if W <= 0 || H <= 0 {
		pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return
	}
	mem, _, _ := pCreateCompatibleDC.Call(hdc)
	bmp, _, _ := pCreateCompatibleBmp.Call(hdc, uintptr(W), uintptr(H))
	old, _, _ := pSelectObject.Call(mem, bmp)
	pSetBkMode.Call(mem, 1) // TRANSPARENT
	p := painter{mem}
	g.regions = g.regions[:0]

	s := engine.Snapshot()
	g.mu.Lock()
	drives := append([]DriveInfo(nil), g.drives...)
	loading := g.loading
	g.mu.Unlock()
	var sel *DriveInfo
	for i := range drives {
		if drives[i].Letter == g.sel {
			sel = &drives[i]
		}
	}
	if g.mode == "verify" && sel != nil && !sel.HasTestFiles {
		g.mode = "full"
	}

	headH, sideW := S(68), S(320)
	g.viewH = H - headH
	p.fill(0, 0, W, H, cBg)

	drawMain(p, s, sel, sideW, headH, W)
	drawSide(p, s, drives, loading, sideW, headH, H)
	drawHeader(p, W, headH)

	pBitBlt.Call(hdc, 0, 0, uintptr(W), uintptr(H), mem, 0, 0, 0x00CC0020)
	pSelectObject.Call(mem, old)
	pDeleteObject.Call(bmp)
	pDeleteDC.Call(mem)
	pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	if hit := hitTest(g.mx, g.my); hit != g.hover {
		g.hover = hit
	}
}

func drawHeader(p painter, W, headH int) {
	p.fill(0, 0, W, headH, cBg)
	p.fill(0, headH-1, W, 1, cLine)
	x, cy := S(22), headH/2
	r := S(19)
	op, _, _ := pSelectObject.Call(p.dc, pen(cRed, max(2, S(3))))
	pArc.Call(p.dc, uintptr(x), uintptr(cy-r), uintptr(x+2*r), uintptr(cy+r), uintptr(x+2*r-S(3)), uintptr(cy+r-S(4)), uintptr(x+S(3)), uintptr(cy+r-S(4)))
	pSelectObject.Call(p.dc, op)
	p.text(x, cy-r, 2*r, 2*r, "TH", fNum(16), cSilver, dtCenter|dtVCenter|dtSingleLine)
	tx := x + 2*r + S(14)
	p.text(tx, cy-S(21), S(600), S(24), "TH DiskCheck", fNum(20), cInk, dtSingleLine)
	p.text(tx, cy+S(3), S(700), S(20), "Descubra se o pen drive, HD externo ou cartão tem mesmo a capacidade que diz ter", fUI(13), cMute, dtSingleLine)
	p.text(W-S(120), 0, S(100), headH, "v"+appVersion, fUI(12), cMute, dtRight|dtVCenter|dtSingleLine)
}

func drawSide(p painter, s Status, drives []DriveInfo, loading bool, sideW, top, H int) {
	p.fill(0, top, sideW, H-top, cSide)
	p.fill(sideW-1, top, 1, H-top, cLine)
	x, y, w := S(18), top+S(18), sideW-S(36)
	p.text(x, y, w, S(22), "Unidades", fNum(15), cSilver, dtSingleLine)
	lbl := "Atualizar"
	if loading {
		lbl = "Procurando..."
	}
	lw := p.textW(lbl, fUI(13)) + S(12)
	ri := addRegion(x+w-lw, y-S(3), lw, S(26), func() { refreshDrives() })
	col := cMute
	if hovered(ri) {
		col = cInk
	}
	p.text(x+w-lw, y-S(3), lw, S(26), lbl, fUI(13), col, dtCenter|dtVCenter|dtSingleLine)
	y += S(36)
	if len(drives) == 0 && !loading {
		p.para(x, y, w, "Nenhuma unidade encontrada. Conecte o pen drive, HD ou cartão e clique em Atualizar.", fUI(13), cMute)
		return
	}
	for i := range drives {
		d := drives[i]
		ch := S(96)
		disabled := d.System || s.Running
		selected := d.Letter == g.sel
		idx := -1
		if !disabled {
			letter := d.Letter
			idx = addRegion(x, y, w, ch, func() { g.sel = letter; g.errMsg = "" })
		}
		border := cLine
		bg := uint32(0xFFFFFFFF)
		if selected {
			border, bg = cRed, cSel
		} else if hovered(idx) {
			border = rgb(0x4a, 0x52, 0x60)
		}
		p.round(x, y, w, ch, S(14), bg, border)
		ink, mute, silver := cInk, cMute, cSilver
		if d.System {
			ink, mute, silver = cMute, rgb(0x60, 0x67, 0x72), cMute
		}
		p.text(x+S(10), y+S(10), S(40), S(44), strings.TrimSuffix(d.Letter, ":"), fNum(28), silver, dtCenter|dtVCenter|dtSingleLine)
		cx, cw := x+S(58), w-S(70)
		name := d.Label
		if name == "" {
			name = "Sem nome"
		}
		if d.System {
			name += " (Windows, protegida)"
		}
		p.text(cx, y+S(10), cw, S(20), name, fUIB(14), ink, dtSingleLine|dtEllipsis)
		var info []string
		for _, v := range []string{d.Model, firstNonEmpty(d.Bus, d.Type), d.FS} {
			if v != "" {
				info = append(info, v)
			}
		}
		p.text(cx, y+S(31), cw, S(18), strings.Join(info, ", "), fUI(12), mute, dtSingleLine|dtEllipsis)
		bw := cw
		p.round(cx, y+S(54), bw, S(6), S(6), cLine, 0xFFFFFFFF)
		if d.Total > 0 {
			used := int(float64(bw) * (1 - float64(d.Free)/float64(d.Total)))
			if used > 0 {
				p.round(cx, y+S(54), max(used, S(6)), S(6), S(6), silver, 0xFFFFFFFF)
			}
		}
		sub := fmt.Sprintf("%s livres de %s", gbs(int64(d.Free)), gbs(int64(d.Total)))
		if d.HasTestFiles {
			sub += ", com arquivos de teste"
		}
		p.text(cx, y+S(66), cw, S(18), sub, fUI(12), mute, dtSingleLine|dtEllipsis)
		y += ch + S(10)
	}
}

func firstNonEmpty(a ...string) string {
	for _, s := range a {
		if s != "" {
			return s
		}
	}
	return ""
}

func drawMain(p painter, s Status, sel *DriveInfo, sideW, headH, W int) {
	x := sideW + S(30)
	w := min(W-x-S(30), S(980))
	y := headH + S(22) - g.scroll
	vis := func(yy, hh int) bool { return yy+hh > headH }
	running := s.Running

	// --- abas de modo
	modes := []struct{ id, label string }{{"full", "Teste de capacidade"}, {"speed", "Teste de velocidade"}, {"verify", "Verificar arquivos de teste"}}
	tx := x
	th := S(38)
	var segX []int
	for _, m := range modes {
		segX = append(segX, tx)
		tx += p.textW(m.label, fUI(14)) + S(34)
	}
	p.round(x, y, tx-x, th, S(12), 0xFFFFFFFF, cLine)
	for i, m := range modes {
		sw := p.textW(m.label, fUI(14)) + S(34)
		disabled := running || (m.id == "verify" && (sel == nil || !sel.HasTestFiles))
		idx := -1
		if !disabled && vis(y, th) {
			id := m.id
			idx = addRegion(segX[i], y, sw, th, func() { g.mode = id; g.errMsg = "" })
		}
		col := cMute
		f := fUI(14)
		if g.mode == m.id {
			p.round(segX[i]+S(2), y+S(2), sw-S(4), th-S(4), S(10), cSilver, 0xFFFFFFFF)
			col, f = cDark, fUIB(14)
		} else if disabled {
			col = rgb(0x5a, 0x61, 0x6c)
		} else if hovered(idx) {
			col = cInk
		}
		p.text(segX[i], y, sw, th, m.label, f, col, dtCenter|dtVCenter|dtSingleLine)
	}
	y += th + S(12)
	y += p.para(x, y, min(w, S(660)), explains[g.mode], fUI(14), cMute) + S(14)

	// --- opções
	if g.mode == "full" {
		p.text(x, y, S(120), S(30), "Quanto testar:", fUI(14), cInk, dtVCenter|dtSingleLine)
		cxp := x + p.textW("Quanto testar:", fUI(14)) + S(12)
		chips := []struct {
			label string
			gb    float64
		}{{"Todo o espaço livre", 0}, {"1 GB", 1}, {"4 GB", 4}, {"8 GB", 8}, {"16 GB", 16}, {"32 GB", 32}}
		for _, c := range chips {
			cw := p.textW(c.label, fUI(13)) + S(24)
			if cxp+cw > x+w {
				break
			}
			idx := -1
			if !running && vis(y, S(30)) {
				v := c.gb
				idx = addRegion(cxp, y, cw, S(30), func() { g.limitGB = v })
			}
			on := g.limitGB == c.gb
			fillC, border, col := uint32(0xFFFFFFFF), cLine, cMute
			if on {
				fillC, border, col = cSel, cRed, cInk
			} else if hovered(idx) {
				border, col = rgb(0x4a, 0x52, 0x60), cInk
			}
			p.round(cxp, y, cw, S(30), S(30), fillC, border)
			p.text(cxp, y, cw, S(30), c.label, fUI(13), col, dtCenter|dtVCenter|dtSingleLine)
			cxp += cw + S(8)
		}
		y += S(42)
	}
	if g.mode != "speed" {
		label := "Apagar os arquivos de teste ao terminar"
		lw := S(26) + p.textW(label, fUI(14))
		idx := -1
		if !running && vis(y, S(24)) {
			idx = addRegion(x, y, lw, S(24), func() { g.delAfter = !g.delAfter })
		}
		bs := S(18)
		border := cLine
		if hovered(idx) {
			border = cSilver
		}
		if g.delAfter {
			p.round(x, y+S(3), bs, bs, S(5), cRed, 0xFFFFFFFF)
			p.line(x+S(4), y+S(12), x+S(8), y+S(16), cInk, max(2, S(2)))
			p.line(x+S(8), y+S(16), x+S(14), y+S(8), cInk, max(2, S(2)))
		} else {
			p.round(x, y+S(3), bs, bs, S(5), 0xFFFFFFFF, border)
		}
		p.text(x+S(26), y, S(500), S(24), label, fUI(14), cInk, dtVCenter|dtSingleLine)
		y += S(36)
	}

	// --- botões
	bh := S(44)
	if !running {
		label := "Escolha uma unidade"
		if sel != nil {
			label = map[string]string{"full": "Testar capacidade de ", "speed": "Medir velocidade de ", "verify": "Verificar "}[g.mode] + sel.Letter
		}
		bw := p.textW(label, fUIB(14)) + S(48)
		idx := -1
		if sel != nil && vis(y, bh) {
			idx = addRegion(x, y, bw, bh, startTest)
		}
		c := cRed
		tc := cInk
		if sel == nil {
			c, tc = rgb(0x5c, 0x26, 0x30), rgb(0xa0, 0x8a, 0x8e)
		} else if hovered(idx) {
			c = cRedHov
		}
		p.round(x, y, bw, bh, S(12), c, 0xFFFFFFFF)
		p.text(x, y, bw, bh, label, fUIB(14), tc, dtCenter|dtVCenter|dtSingleLine)
	} else {
		label := "Cancelar teste"
		bw := p.textW(label, fUIB(14)) + S(48)
		idx := -1
		if vis(y, bh) {
			idx = addRegion(x, y, bw, bh, func() {
				if msgBox("O teste para agora e o resultado parcial é descartado.", "Cancelar o teste?", mbYesNo|mbIconQ) == 6 {
					engine.Cancel()
				}
			})
		}
		border := cLine
		if hovered(idx) {
			border = cSilver
		}
		p.round(x, y, bw, bh, S(12), 0xFFFFFFFF, border)
		p.text(x, y, bw, bh, label, fUIB(14), cInk, dtCenter|dtVCenter|dtSingleLine)
	}
	y += bh + S(10)
	if g.errMsg != "" {
		y += p.para(x, y, w, g.errMsg, fUI(13), rgb(0xff, 0x8a, 0x96)) + S(6)
	}
	y += S(12)

	// --- painel do mapa
	panelTop := y
	pad := S(20)
	ix, iw := x+pad, w-2*pad
	yy := y + pad
	pct := 0
	if running || s.Result != nil {
		pct = int(s.Percent)
	}
	pctTxt := fmt.Sprintf("%d%%", pct)
	pw := p.textW("100%", fNum(52)) + S(16)
	phaseLabels := map[string]string{"prep": "Preparando", "write": "Gravando", "verify": "Lendo e conferindo", "cleanup": "Apagando arquivos de teste", "done": "Concluído", "idle": "Aguardando"}
	ph := phaseLabels[s.Phase]
	if ph == "" {
		ph = "Aguardando"
	}
	sub := "Escolha uma unidade e inicie um teste"
	if running {
		sub = "Unidade " + s.Drive
		if s.PhaseTotal > 0 {
			sub += fmt.Sprintf(", %s de %s", gbs(s.PhaseDone), gbs(s.PhaseTotal))
		}
	} else if s.Error != "" {
		sub = s.Error
	} else if s.Result != nil {
		sub = "Veja o resultado abaixo"
	}
	// fundo do painel é desenhado depois de saber a altura: reserva aqui
	contentStart := yy
	_ = contentStart
	type deferred func()
	var draws []deferred
	draws = append(draws, func() {
		p.text(ix, yy, pw, S(60), pctTxt, fNum(52), cInk, dtSingleLine|dtVCenter)
		p.text(ix+pw, yy+S(8), iw-pw, S(24), ph, fNum(17), cInk, dtSingleLine)
		p.text(ix+pw, yy+S(32), iw-pw, S(20), sub, fUI(13), cMute, dtSingleLine|dtEllipsis)
	})
	mapY := yy + S(76)
	cols, rows := 40, 10
	gap := max(2, S(3))
	cell := (iw - gap*(cols-1)) / cols
	gridH := rows*cell + (rows-1)*gap
	legendY := mapY + gridH + S(12)
	statsY := legendY + S(30)
	graphY := statsY + S(62)
	graphH := S(80)
	panelH := graphY + graphH + pad - y
	p.round(x, panelTop, w, panelH, S(18), cPanel, cLine)
	for _, d := range draws {
		d()
	}

	// células
	state := make([]uint32, cols*rows)
	for i := range state {
		state[i] = cCell
	}
	if running && s.PhaseTotal > 0 {
		n := int(int64(len(state)) * s.PhaseDone / s.PhaseTotal)
		for i := range state {
			switch {
			case s.Phase == "write" && i < n:
				state[i] = cSilver
			case s.Phase == "verify" && i < n:
				state[i] = cOK
			case s.Phase == "verify":
				state[i] = cSilver
			}
		}
	}
	if !running && s.Result != nil && s.Result.Mode != "speed" {
		for i := range state {
			state[i] = cOK
		}
	}
	for _, b := range s.BadCells {
		if b >= 0 && b < len(state) {
			state[b] = cRed
		}
	}
	for i, c := range state {
		cx := ix + (i%cols)*(cell+gap)
		cy := mapY + (i/cols)*(cell+gap)
		p.fill(cx, cy, cell, cell, c)
	}
	lx := ix
	for _, l := range []struct {
		c uint32
		t string
	}{{cSilver, "Gravado"}, {cOK, "Lido e conferido"}, {cRed, "Dados corrompidos ou perdidos"}} {
		p.fill(lx, legendY+S(4), S(10), S(10), l.c)
		p.text(lx+S(16), legendY, S(300), S(18), l.t, fUI(12), cMute, dtSingleLine)
		lx += S(16) + p.textW(l.t, fUI(12)) + S(18)
	}
	// estatísticas
	stat := func(v string, ok bool) string {
		if !ok {
			return "–"
		}
		return v
	}
	elapsed := "–"
	if running {
		elapsed = dur(s.Elapsed)
	} else if s.Result != nil {
		elapsed = dur(s.Result.Seconds)
	}
	badTxt := "–"
	if running || s.Result != nil {
		badTxt = "nada"
		if s.Bad > 0 {
			badTxt = gbs(s.Bad)
		}
	}
	stats := []struct{ v, l string }{
		{stat(fmt.Sprintf("%.1f MB/s", s.SpeedMBs), running && s.SpeedMBs > 0), "Velocidade agora"},
		{stat(fmt.Sprintf("%.1f MB/s", s.AvgMBs), running && s.AvgMBs > 0), "Média da etapa"},
		{stat(dur(s.ETASec), running), "Falta nesta etapa"},
		{elapsed, "Tempo decorrido"},
		{badTxt, "Corrompido até agora"},
	}
	colW := iw / len(stats)
	for i, st := range stats {
		sx := ix + i*colW
		p.fill(sx, statsY, colW-S(14), 1, cLine)
		c := cInk
		if i == 4 && s.Bad > 0 {
			c = cRed
		}
		p.text(sx, statsY+S(8), colW-S(14), S(28), st.v, fNum(20), c, dtSingleLine)
		p.text(sx, statsY+S(36), colW-S(14), S(18), st.l, fUI(12), cMute, dtSingleLine)
	}
	// gráfico de velocidade
	if h := s.History; len(h) >= 2 {
		mx := 0.0
		for _, v := range h {
			if v > mx {
				mx = v
			}
		}
		mx *= 1.15
		if mx <= 0 {
			mx = 1
		}
		p.text(ix, graphY, S(200), S(16), fmt.Sprintf("%.0f MB/s", mx), fUI(11), cMute, dtSingleLine)
		gy := func(v float64) int { return graphY + graphH - int(v/mx*float64(graphH-S(18))) }
		for i := 1; i < len(h); i++ {
			x0 := ix + (i-1)*iw/(len(h)-1)
			x1 := ix + i*iw/(len(h)-1)
			c := cSilver
			if i < len(s.HistPhase) && s.HistPhase[i] == "verify" {
				c = cOK
			}
			p.line(x0, gy(h[i-1]), x1, gy(h[i]), c, max(2, S(2)))
		}
	}
	y = panelTop + panelH + S(22)

	// --- resultado
	if r := s.Result; r != nil {
		y = drawResult(p, r, x, y, w) + S(22)
	}

	// --- ajuda
	p.text(x, y, w, S(22), "Como o teste funciona", fNum(15), cSilver, dtSingleLine)
	y += S(28)
	y += p.para(x, y, min(w, S(720)), helpText, fUI(13), cMute) + S(30)

	g.contentH = y + g.scroll - headH
}

func verdictColor(v string) uint32 {
	switch v {
	case "ok", "ok_partial":
		return cOK
	case "speed":
		return cSilver
	case "fake":
		return cRed
	}
	return cWarn
}

func reportRows(r *Result) [][2]string {
	rows := [][2]string{}
	add := func(cond bool, a, b string) {
		if cond {
			rows = append(rows, [2]string{a, b})
		}
	}
	model := r.Drive
	if r.Model != "" {
		model += " (" + r.Model + ")"
	}
	add(true, "Unidade", model)
	add(true, "Capacidade informada", gbs(int64(r.Reported)))
	add(r.Mode != "speed", "Já ocupado por seus arquivos", gbs(int64(r.UsedBefore)))
	add(true, "Dados testados", gbs(r.Tested))
	add(r.Mode != "speed", "Voltaram certos", gbs(r.OK))
	bad := "nada"
	if r.Bad > 0 {
		bad = gbs(r.Bad)
	}
	add(true, "Corrompidos ou perdidos", bad)
	add(r.RealEstimate > 0, "Capacidade real estimada", "~"+gbs(r.RealEstimate))
	add(r.WriteMBs > 0, "Velocidade de gravação", fmt.Sprintf("%.1f MB/s", r.WriteMBs))
	add(r.ReadMBs > 0, "Velocidade de leitura", fmt.Sprintf("%.1f MB/s", r.ReadMBs))
	add(r.WriteErrors+r.ReadErrors > 0, "Erros de gravação / leitura", fmt.Sprintf("%d / %d", r.WriteErrors, r.ReadErrors))
	add(true, "Duração", dur(r.Seconds))
	return rows
}

func drawResult(p painter, r *Result, x, y, w int) int {
	col := verdictColor(r.Verdict)
	pad := S(22)
	ix, iw := x+pad+S(6), w-2*pad-S(6)
	rows := reportRows(r)
	// mede a altura
	titleH := S(36)
	detailH := p.measure(min(iw, S(720)), r.Detail, fUI(14))
	rowH := S(32)
	notesTxt := ""
	if len(r.Notes) > 0 {
		notesTxt = "• " + strings.Join(r.Notes, "\n• ")
	}
	notesH := 0
	if notesTxt != "" {
		notesH = p.measure(min(iw, S(720)), notesTxt, fUI(13)) + S(12)
	}
	btnH := S(40)
	h := pad + titleH + S(4) + detailH + S(16) + len(rows)*rowH + notesH + S(16) + btnH + pad
	p.round(x, y, w, h, S(18), cPanel, cLine)
	p.round(x, y, S(10), h, S(10), col, 0xFFFFFFFF)
	p.fill(x+S(5), y+1, S(6), h-2, cPanel)
	yy := y + pad
	p.text(ix, yy, iw, titleH, r.Title, fNum(26), col, dtSingleLine|dtEllipsis)
	yy += titleH + S(4)
	yy += p.para(ix, yy, min(iw, S(720)), r.Detail, fUI(14), cInk) + S(16)
	tw := min(iw, S(660))
	for _, row := range rows {
		p.text(ix, yy, tw, rowH, row[0], fUI(14), cInk, dtVCenter|dtSingleLine)
		p.text(ix, yy, tw, rowH, row[1], fNumReg(15), cInk, dtVCenter|dtSingleLine|dtRight)
		p.fill(ix, yy+rowH-1, tw, 1, cLine)
		yy += rowH
	}
	if notesTxt != "" {
		yy += S(12)
		yy += p.para(ix, yy, min(iw, S(720)), notesTxt, fUI(13), cMute)
	}
	yy += S(16)
	label := "Salvar relatório na Área de Trabalho"
	bw := p.textW(label, fUIB(13)) + S(36)
	idx := -1
	if yy+btnH > S(68) {
		rr := r
		idx = addRegion(ix, yy, bw, btnH, func() { saveReport(rr) })
	}
	border := cLine
	if hovered(idx) {
		border = cSilver
	}
	p.round(ix, yy, bw, btnH, S(12), 0xFFFFFFFF, border)
	p.text(ix, yy, bw, btnH, label, fUIB(13), cInk, dtCenter|dtVCenter|dtSingleLine)
	return y + h
}

// ---------------------------------------------------------------- ações

func startTest() {
	g.mu.Lock()
	var d *DriveInfo
	for i := range g.drives {
		if g.drives[i].Letter == g.sel {
			d = &g.drives[i]
		}
	}
	g.mu.Unlock()
	if d == nil {
		return
	}
	g.errMsg = ""
	if g.mode == "full" {
		amount := fmt.Sprintf("todo o espaço livre (%s)", gbs(int64(d.Free)))
		if g.limitGB > 0 {
			amount = fmt.Sprintf("%.0f GB", g.limitGB)
		}
		name := d.Letter
		if d.Label != "" {
			name += " (" + d.Label + ")"
		}
		txt := fmt.Sprintf("Vou gravar %s de dados de teste em %s e depois ler tudo de volta.\n\nSeus arquivos não serão apagados. Não remova a unidade durante o teste. Em pen drives lentos isso pode levar horas.\n\nComeçar?", amount, name)
		if msgBox(txt, "Testar capacidade", mbOKCancel|mbIconQ) != 1 {
			return
		}
	}
	lim := 0.0
	if g.mode == "full" {
		lim = g.limitGB
	}
	if err := engine.Start(StartReq{Drive: d.Letter, Mode: g.mode, LimitGB: lim, DeleteAfter: g.delAfter}); err != nil {
		g.errMsg = err.Error()
		return
	}
	g.scroll = 0
}

func desktopDir() string {
	buf := make([]uint16, 260)
	r, _, _ := pSHGetFolderPath.Call(0, 0x10, 0, 0, uintptr(unsafe.Pointer(&buf[0])))
	if r == 0 {
		if d := syscall.UTF16ToString(buf); d != "" {
			return d
		}
	}
	h, _ := os.UserHomeDir()
	return h
}

func saveReport(r *Result) {
	var b strings.Builder
	fmt.Fprintf(&b, "TH DiskCheck v%s - relatório\r\n%s\r\n\r\n%s\r\n%s\r\n\r\n", appVersion, r.FinishedAt, r.Title, r.Detail)
	for _, row := range reportRows(r) {
		fmt.Fprintf(&b, "%s: %s\r\n", row[0], row[1])
	}
	if len(r.Notes) > 0 {
		b.WriteString("\r\nObservações:\r\n")
		for _, n := range r.Notes {
			b.WriteString("- " + n + "\r\n")
		}
	}
	name := fmt.Sprintf("THDiskCheck_%s_%s.txt", strings.TrimSuffix(r.Drive, ":"), strings.NewReplacer("/", "-", ":", "-", " ", "_").Replace(r.FinishedAt))
	path := filepath.Join(desktopDir(), name)
	if err := os.WriteFile(path, []byte(""+b.String()), 0o644); err != nil {
		msgBox("Não foi possível salvar o relatório: "+err.Error(), "TH DiskCheck", mbIconErr)
		return
	}
	msgBox("Relatório salvo em:\n"+path, "TH DiskCheck", mbIconInfo)
}

// ---------------------------------------------------------------- formatação

func gbs(n int64) string {
	f := float64(n)
	switch {
	case f >= 1e12:
		return fmt.Sprintf("%.2f TB", f/1e12)
	case f >= 1e11:
		return fmt.Sprintf("%.0f GB", f/1e9)
	case f >= 1e9:
		return fmt.Sprintf("%.1f GB", f/1e9)
	case f >= 1e6:
		return fmt.Sprintf("%.0f MB", f/1e6)
	}
	return fmt.Sprintf("%.0f KB", f/1e3)
}

func dur(sec float64) string {
	if sec <= 0 || sec != sec || sec > 1e9 {
		return "–"
	}
	s := int(sec + 0.5)
	h, m, x := s/3600, s%3600/60, s%60
	switch {
	case h > 0:
		return fmt.Sprintf("%dh %02dmin", h, m)
	case m > 0:
		return fmt.Sprintf("%dmin %02ds", m, x)
	}
	return fmt.Sprintf("%ds", x)
}
