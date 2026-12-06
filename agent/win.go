//go:build windows

package main

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

const (
	smCxScreen = 0
	smCyScreen = 1
	srcCopy    = 0x00CC0020
	biRGB      = 0
	dibRGB     = 0

	inputMouse    = 0
	inputKeyboard = 1

	mouseLeftDown   = 0x0002
	mouseLeftUp     = 0x0004
	mouseRightDown  = 0x0008
	mouseRightUp    = 0x0010
	mouseMiddleDown = 0x0020
	mouseMiddleUp   = 0x0040
	mouseWheel      = 0x0800
	mouseHWheel     = 0x1000

	keyUp       = 0x0002
	keyUnicode  = 0x0004
	keyExtended = 0x0001
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	advapi32 = syscall.NewLazyDLL("advapi32.dll")

	procGetDC                  = user32.NewProc("GetDC")
	procReleaseDC              = user32.NewProc("ReleaseDC")
	procGetSystemMetrics       = user32.NewProc("GetSystemMetrics")
	procSetProcessDPIAware     = user32.NewProc("SetProcessDPIAware")
	procSetCursorPos           = user32.NewProc("SetCursorPos")
	procSendInput              = user32.NewProc("SendInput")
	procMapVirtualKey          = user32.NewProc("MapVirtualKeyW")
	procCreateCompatibleDC     = gdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBitmap = gdi32.NewProc("CreateCompatibleBitmap")
	procSelectObject           = gdi32.NewProc("SelectObject")
	procBitBlt                 = gdi32.NewProc("BitBlt")
	procDeleteDC               = gdi32.NewProc("DeleteDC")
	procDeleteObject           = gdi32.NewProc("DeleteObject")
	procGetDIBits              = gdi32.NewProc("GetDIBits")
	procCheckTokenMembership   = advapi32.NewProc("CheckTokenMembership")
	procAllocInitSid           = advapi32.NewProc("AllocateAndInitializeSid")
	procFreeSid                = advapi32.NewProc("FreeSid")
)

type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

type bitmapInfo struct {
	Header bitmapInfoHeader
	Colors [1]uint32
}

type mouseInput struct {
	Dx        int32
	Dy        int32
	MouseData uint32
	Flags     uint32
	Time      uint32
	ExtraInfo uintptr
}

type keybdInput struct {
	Vk        uint16
	Scan      uint16
	Flags     uint32
	Time      uint32
	ExtraInfo uintptr
}

type winInput struct {
	Type uint32
	_    uint32
	Mi   mouseInput
}

func initPlatform() {
	procSetProcessDPIAware.Call()
}

func isElevated() bool {
	var auth [6]byte
	auth[5] = 5
	var sid uintptr
	r, _, _ := procAllocInitSid.Call(uintptr(unsafe.Pointer(&auth)), 2, 32, 544, 0, 0, 0, 0, 0, 0, uintptr(unsafe.Pointer(&sid)))
	if r == 0 || sid == 0 {
		return false
	}
	defer procFreeSid.Call(sid)
	var member int32
	r, _, _ = procCheckTokenMembership.Call(0, sid, uintptr(unsafe.Pointer(&member)))
	return r != 0 && member != 0
}

func getDC(hwnd uintptr) uintptr {
	r, _, _ := procGetDC.Call(hwnd)
	return r
}

func releaseDC(hwnd, dc uintptr) {
	_, _, _ = procReleaseDC.Call(hwnd, dc)
}

func getSystemMetrics(n int32) int32 {
	r, _, _ := procGetSystemMetrics.Call(uintptr(n))
	return int32(r)
}

func screenSize() (int, int) {
	return int(getSystemMetrics(smCxScreen)), int(getSystemMetrics(smCyScreen))
}

func setCursorPos(x, y int32) bool {
	r, _, _ := procSetCursorPos.Call(uintptr(x), uintptr(y))
	return r != 0
}

func sendInput(ins []winInput) error {
	if len(ins) == 0 {
		return nil
	}
	r, _, errno := procSendInput.Call(uintptr(len(ins)), uintptr(unsafe.Pointer(&ins[0])), unsafe.Sizeof(ins[0]))
	if r == 0 {
		return errno
	}
	return nil
}

func mapScan(vk uint16) uint16 {
	r, _, _ := procMapVirtualKey.Call(uintptr(vk), 0)
	return uint16(r)
}

func captureScreen() (*image.RGBA, error) {
	w, h := screenSize()
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("ukuran layar tidak wajar: %dx%d", w, h)
	}
	screenDC := getDC(0)
	if screenDC == 0 {
		return nil, fmt.Errorf("GetDC gagal")
	}
	defer releaseDC(0, screenDC)
	memDC, _, _ := procCreateCompatibleDC.Call(screenDC)
	if memDC == 0 {
		return nil, fmt.Errorf("CreateCompatibleDC gagal")
	}
	defer procDeleteDC.Call(memDC)
	bmp, _, _ := procCreateCompatibleBitmap.Call(screenDC, uintptr(w), uintptr(h))
	if bmp == 0 {
		return nil, fmt.Errorf("CreateCompatibleBitmap gagal")
	}
	defer procDeleteObject.Call(bmp)
	old, _, _ := procSelectObject.Call(memDC, bmp)
	if old == 0 {
		return nil, fmt.Errorf("SelectObject gagal")
	}
	defer procSelectObject.Call(memDC, old)
	ok, _, _ := procBitBlt.Call(memDC, 0, 0, uintptr(w), uintptr(h), screenDC, 0, 0, srcCopy)
	if ok == 0 {
		return nil, fmt.Errorf("BitBlt gagal")
	}
	info := bitmapInfo{}
	info.Header.Size = uint32(unsafe.Sizeof(info.Header))
	info.Header.Width = int32(w)
	info.Header.Height = -int32(h)
	info.Header.Planes = 1
	info.Header.BitCount = 32
	info.Header.Compression = biRGB
	pixels := make([]byte, w*h*4)
	lines, _, _ := procGetDIBits.Call(memDC, bmp, 0, uintptr(h), uintptr(unsafe.Pointer(&pixels[0])), uintptr(unsafe.Pointer(&info)), dibRGB)
	if int32(lines) != int32(h) {
		return nil, fmt.Errorf("GetDIBits hanya membaca %d dari %d baris", int32(lines), h)
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < w*h; i++ {
		img.Pix[i*4] = pixels[i*4+2]
		img.Pix[i*4+1] = pixels[i*4+1]
		img.Pix[i*4+2] = pixels[i*4]
		img.Pix[i*4+3] = 0xFF
	}
	return img, nil
}

func resizeRGBA(src *image.RGBA, nw, nh int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	for y := 0; y < nh; y++ {
		fy := (float64(y)+0.5)*float64(sh)/float64(nh) - 0.5
		y0 := int(fy)
		if y0 < 0 {
			y0 = 0
		}
		y1 := y0 + 1
		if y1 >= sh {
			y1 = sh - 1
		}
		wy := fy - float64(y0)
		for x := 0; x < nw; x++ {
			fx := (float64(x)+0.5)*float64(sw)/float64(nw) - 0.5
			x0 := int(fx)
			if x0 < 0 {
				x0 = 0
			}
			x1 := x0 + 1
			if x1 >= sw {
				x1 = sw - 1
			}
			wx := fx - float64(x0)
			for c := 0; c < 4; c++ {
				p00 := float64(src.Pix[(y0*sw+x0)*4+c])
				p10 := float64(src.Pix[(y0*sw+x1)*4+c])
				p01 := float64(src.Pix[(y1*sw+x0)*4+c])
				p11 := float64(src.Pix[(y1*sw+x1)*4+c])
				v := (p00*(1-wx)+p10*wx)*(1-wy) + (p01*(1-wx)+p11*wx)*wy
				dst.Pix[(y*nw+x)*4+c] = uint8(v + 0.5)
			}
		}
	}
	return dst
}

func captureJPEG(quality, maxWidth int) ([]byte, error) {
	var img *image.RGBA
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		img, err = captureScreen()
		if err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err != nil {
		return nil, err
	}
	out := img
	if bw := img.Bounds().Dx(); maxWidth > 0 && maxWidth < bw {
		nh := img.Bounds().Dy() * maxWidth / bw
		if nh < 1 {
			nh = 1
		}
		out = resizeRGBA(img, maxWidth, nh)
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, out, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func doMouseMove(x, y int) error {
	if !setCursorPos(int32(x), int32(y)) {
		return fmt.Errorf("SetCursorPos gagal")
	}
	return nil
}

func doMouseClick(x, y int, button string) error {
	var down, up uint32
	switch button {
	case "left":
		down, up = mouseLeftDown, mouseLeftUp
	case "right":
		down, up = mouseRightDown, mouseRightUp
	case "middle":
		down, up = mouseMiddleDown, mouseMiddleUp
	default:
		return fmt.Errorf("button harus left, right, atau middle")
	}
	if !setCursorPos(int32(x), int32(y)) {
		return fmt.Errorf("SetCursorPos gagal")
	}
	time.Sleep(15 * time.Millisecond)
	if err := sendInput([]winInput{{Type: inputMouse, Mi: mouseInput{Flags: down}}}); err != nil {
		return err
	}
	time.Sleep(30 * time.Millisecond)
	return sendInput([]winInput{{Type: inputMouse, Mi: mouseInput{Flags: up}}})
}

func doMouseScroll(dx, dy int) error {
	var ins []winInput
	if dy != 0 {
		ins = append(ins, winInput{Type: inputMouse, Mi: mouseInput{Flags: mouseWheel, MouseData: uint32(int32(dy) * 120)}})
	}
	if dx != 0 {
		ins = append(ins, winInput{Type: inputMouse, Mi: mouseInput{Flags: mouseHWheel, MouseData: uint32(int32(dx) * 120)}})
	}
	return sendInput(ins)
}

func unicodeInput(r rune, up bool) winInput {
	var in winInput
	in.Type = inputKeyboard
	ki := (*keybdInput)(unsafe.Pointer(&in.Mi))
	ki.Scan = uint16(r)
	ki.Flags = keyUnicode
	if up {
		ki.Flags |= keyUp
	}
	return in
}

func isExtendedVK(vk uint16) bool {
	switch vk {
	case 0x21, 0x22, 0x23, 0x24, 0x25, 0x26, 0x27, 0x28, 0x2D, 0x2E:
		return true
	}
	return false
}

func vkInput(vk uint16, up bool) winInput {
	var in winInput
	in.Type = inputKeyboard
	ki := (*keybdInput)(unsafe.Pointer(&in.Mi))
	ki.Vk = vk
	ki.Scan = mapScan(vk)
	if isExtendedVK(vk) {
		ki.Flags = keyExtended
	}
	if up {
		ki.Flags |= keyUp
	}
	return in
}

func doKeyType(text string) error {
	runes := []rune(text)
	for i := 0; i < len(runes); i += 100 {
		end := i + 100
		if end > len(runes) {
			end = len(runes)
		}
		var ins []winInput
		for _, ru := range runes[i:end] {
			if ru > 0xFFFF {
				hi, lo := utf16.EncodeRune(ru)
				ins = append(ins, unicodeInput(hi, false), unicodeInput(hi, true))
				ins = append(ins, unicodeInput(lo, false), unicodeInput(lo, true))
			} else {
				ins = append(ins, unicodeInput(ru, false), unicodeInput(ru, true))
			}
		}
		if err := sendInput(ins); err != nil {
			return err
		}
	}
	return nil
}

var namedKeys = map[string]uint16{
	"enter": 0x0D, "tab": 0x09, "esc": 0x1B, "space": 0x20,
	"backspace": 0x08, "delete": 0x2E, "insert": 0x2D,
	"up": 0x26, "down": 0x28, "left": 0x25, "right": 0x27,
	"home": 0x24, "end": 0x23, "pageup": 0x21, "pagedown": 0x22,
	"win": 0x5B, "ctrl": 0x11, "alt": 0x12, "shift": 0x10,
	"f1": 0x70, "f2": 0x71, "f3": 0x72, "f4": 0x73, "f5": 0x74, "f6": 0x75,
	"f7": 0x76, "f8": 0x77, "f9": 0x78, "f10": 0x79, "f11": 0x7A, "f12": 0x7B,
}

var modifierKeys = map[string]uint16{
	"ctrl": 0x11, "alt": 0x12, "shift": 0x10, "win": 0x5B,
}

func doKeyPress(key string) error {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(key)), "+")
	if len(parts) == 0 || parts[0] == "" {
		return fmt.Errorf("key tidak boleh kosong")
	}
	var mods []uint16
	for _, p := range parts[:len(parts)-1] {
		vk, ok := modifierKeys[strings.TrimSpace(p)]
		if !ok {
			return fmt.Errorf("modifier tidak dikenal: %s", p)
		}
		mods = append(mods, vk)
	}
	last := strings.TrimSpace(parts[len(parts)-1])
	var keyIns []winInput
	if vk, ok := namedKeys[last]; ok {
		keyIns = append(keyIns, vkInput(vk, false), vkInput(vk, true))
	} else if len([]rune(last)) == 1 {
		ru := []rune(last)[0]
		if len(mods) > 0 {
			var vk uint16
			switch {
			case ru >= 'a' && ru <= 'z':
				vk = uint16(ru - 'a' + 'A')
			case ru >= 'A' && ru <= 'Z':
				vk = uint16(ru)
			case ru >= '0' && ru <= '9':
				vk = uint16(ru)
			}
			if vk != 0 {
				keyIns = append(keyIns, vkInput(vk, false), vkInput(vk, true))
			} else {
				keyIns = append(keyIns, unicodeInput(ru, false), unicodeInput(ru, true))
			}
		} else {
			keyIns = append(keyIns, unicodeInput(ru, false), unicodeInput(ru, true))
		}
	} else {
		return fmt.Errorf("key tidak dikenal: %s", last)
	}
	if len(mods) == 0 {
		return sendInput(keyIns)
	}
	var downIns []winInput
	for _, vk := range mods {
		downIns = append(downIns, vkInput(vk, false))
	}
	if err := sendInput(downIns); err != nil {
		return err
	}
	time.Sleep(25 * time.Millisecond)
	if err := sendInput(keyIns); err != nil {
		return err
	}
	time.Sleep(25 * time.Millisecond)
	var upIns []winInput
	for i := len(mods) - 1; i >= 0; i-- {
		upIns = append(upIns, vkInput(mods[i], true))
	}
	return sendInput(upIns)
}
