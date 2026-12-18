//go:build windows

package main

import (
	"encoding/binary"
	"fmt"
	"log"
	"math"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"zendraw/internal/storage"
	webassets "zendraw/web"
)

const (
	dwmwaUseImmersiveDarkMode = 20
	dwmwaBorderColor          = 34
	dwmwaCaptionColor         = 35

	colorBg0A0A0A     = uint32(0x000A0A0A)
	colorBorder1E1E1E = uint32(0x001E1E1E)

	wmSetIcon = 0x0080
	iconSmall = 0
	iconBig   = 1
)

func resolveBaseDir() string {
	if dir, err := os.UserConfigDir(); err == nil && dir != "" {
		return filepath.Join(dir, "ZenDraw")
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		return filepath.Join(filepath.Dir(exe), "ZenDraw")
	}
	return "ZenDraw"
}

func newAssetHandler(store *storage.Store) http.Handler {
	fileServer := http.FileServer(http.FS(webassets.FS))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if store != nil && store.ServeAPI(w, r) {
			return
		}

		w.Header().Set("Cache-Control", "no-cache")
		switch strings.ToLower(path.Ext(r.URL.Path)) {
		case ".wasm":
			w.Header().Set("Content-Type", "application/wasm")
		case ".ttf":
			w.Header().Set("Content-Type", "font/ttf")
		case ".js":
			w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		case ".svg":
			w.Header().Set("Content-Type", "image/svg+xml")
		}
		fileServer.ServeHTTP(w, r)
	})
}

type point2D struct {
	x, y float64
}

func buildZenDrawCurvePoints() []point2D {
	pts := make([]point2D, 0, 36)
	pts = append(pts, point2D{18, 19}, point2D{38, 19})

	// Top-right quadratic Bezier: (38,19) -> (49.875,19) -> (43,24)
	const steps = 14
	for i := 1; i <= steps; i++ {
		t := float64(i) / steps
		u := 1 - t
		x := u*u*38 + 2*u*t*49.875 + t*t*43
		y := u*u*19 + 2*u*t*19 + t*t*24
		pts = append(pts, point2D{x, y})
	}

	// Diagonal to (21,40) and bottom-left quadratic Bezier: (21,40) -> (14.125,45) -> (26,45)
	pts = append(pts, point2D{21, 40})
	for i := 1; i <= steps; i++ {
		t := float64(i) / steps
		u := 1 - t
		x := u*u*21 + 2*u*t*14.125 + t*t*26
		y := u*u*40 + 2*u*t*45 + t*t*45
		pts = append(pts, point2D{x, y})
	}

	pts = append(pts, point2D{46, 45})
	return pts
}

func distToSegment(px, py float64, a, b point2D) float64 {
	dx := b.x - a.x
	dy := b.y - a.y
	lenSq := dx*dx + dy*dy
	if lenSq == 0 {
		return math.Hypot(px-a.x, py-a.y)
	}
	t := ((px-a.x)*dx + (py-a.y)*dy) / lenSq
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return math.Hypot(px-(a.x+t*dx), py-(a.y+t*dy))
}

func buildZenDrawIconICO(size int) []byte {
	curve := buildZenDrawCurvePoints()

	const (
		bgR, bgG, bgB         = 0x0E, 0x0E, 0x0E
		borderR, borderG, borderB = 0x26, 0x26, 0x26
		inkR, inkG, inkB      = 0xE2, 0xE2, 0xE2
		amberR, amberG, amberB = 0xD4, 0x9A, 0x6A
	)

	const subSamples = 4
	pix := make([]byte, size*size*4)
	andRowBytes := ((size + 31) / 32) * 4
	andMask := make([]byte, size*andRowBytes)

	scale := 64.0 / float64(size)
	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			var sumR, sumG, sumB, sumA float64
			for sy := 0; sy < subSamples; sy++ {
				y := (float64(py) + (float64(sy)+0.5)/subSamples) * scale
				for sx := 0; sx < subSamples; sx++ {
					x := (float64(px) + (float64(sx)+0.5)/subSamples) * scale

					// Rounded squircle SDF for rect(1.5, 1.5, 61, 61, rx=15)
					qx := math.Abs(x-32.0) - 15.5
					qy := math.Abs(y-32.0) - 15.5
					outDist := math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - 15.0
					if outDist > 0.75 {
						continue
					}

					r, g, b := float64(bgR), float64(bgG), float64(bgB)
					if outDist >= -0.75 {
						r, g, b = float64(borderR), float64(borderG), float64(borderB)
					}

					// Flowing Z-curve (stroke-width 4.2 -> radius 2.1)
					minCurveDist := math.MaxFloat64
					for i := 0; i < len(curve)-1; i++ {
						if d := distToSegment(x, y, curve[i], curve[i+1]); d < minCurveDist {
							minCurveDist = d
						}
					}
					if minCurveDist <= 2.1 {
						r, g, b = float64(inkR), float64(inkG), float64(inkB)
					}

					// Endpoint node circles at (18, 19) and (46, 45)
					dc := math.Min(math.Hypot(x-18.0, y-19.0), math.Hypot(x-46.0, y-45.0))
					if dc <= 3.7 {
						r, g, b = float64(amberR), float64(amberG), float64(amberB)
					} else if dc <= 5.3 {
						r, g, b = float64(bgR), float64(bgG), float64(bgB)
					}

					sumR += r
					sumG += g
					sumB += b
					sumA += 1.0
				}
			}

			// DIB pixels are stored bottom-up in BGRA order.
			dibY := size - 1 - py
			off := (dibY*size + px) * 4
			if sumA > 0 {
				invCount := 1.0 / float64(subSamples*subSamples)
				pix[off+0] = byte(math.Round(sumB / sumA))
				pix[off+1] = byte(math.Round(sumG / sumA))
				pix[off+2] = byte(math.Round(sumR / sumA))
				pix[off+3] = byte(math.Round(sumA * invCount * 255.0))
			} else {
				andMask[dibY*andRowBytes+(px/8)] |= 1 << (7 - uint(px%8))
			}
		}
	}

	const (
		iconDirSize  = 6
		dirEntrySize = 16
		bihSize      = 40
	)
	dibSize := bihSize + len(pix) + len(andMask)
	ico := make([]byte, iconDirSize+dirEntrySize+dibSize)

	// ICONDIR
	binary.LittleEndian.PutUint16(ico[0:2], 0)
	binary.LittleEndian.PutUint16(ico[2:4], 1)
	binary.LittleEndian.PutUint16(ico[4:6], 1)

	// ICONDIRENTRY
	dimByte := byte(size)
	if size >= 256 {
		dimByte = 0
	}
	ico[6] = dimByte
	ico[7] = dimByte
	ico[8] = 0
	ico[9] = 0
	binary.LittleEndian.PutUint16(ico[10:12], 1)
	binary.LittleEndian.PutUint16(ico[12:14], 32)
	binary.LittleEndian.PutUint32(ico[14:18], uint32(dibSize))
	binary.LittleEndian.PutUint32(ico[18:22], iconDirSize+dirEntrySize)

	// BITMAPINFOHEADER
	dib := ico[iconDirSize+dirEntrySize:]
	binary.LittleEndian.PutUint32(dib[0:4], bihSize)
	binary.LittleEndian.PutUint32(dib[4:8], uint32(size))
	binary.LittleEndian.PutUint32(dib[8:12], uint32(size*2))
	binary.LittleEndian.PutUint16(dib[12:14], 1)
	binary.LittleEndian.PutUint16(dib[14:16], 32)
	binary.LittleEndian.PutUint32(dib[16:20], 0) // BI_RGB
	binary.LittleEndian.PutUint32(dib[20:24], uint32(len(pix)))

	copy(dib[bihSize:], pix)
	copy(dib[bihSize+len(pix):], andMask)
	return ico
}

func applyWindowIcon(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	user32 := syscall.NewLazyDLL("user32.dll")
	createIconFromResourceEx := user32.NewProc("CreateIconFromResourceEx")
	sendMessageW := user32.NewProc("SendMessageW")
	if createIconFromResourceEx.Find() != nil || sendMessageW.Find() != nil {
		return
	}

	const icoHeaderSize = 22
	ico32 := buildZenDrawIconICO(32)
	dib32 := ico32[icoHeaderSize:]
	hIconSmall, _, _ := createIconFromResourceEx.Call(
		uintptr(unsafe.Pointer(&dib32[0])),
		uintptr(len(dib32)),
		1,
		0x00030000,
		32,
		32,
		0,
	)
	if hIconSmall != 0 {
		_, _, _ = sendMessageW.Call(hwnd, wmSetIcon, iconSmall, hIconSmall)
	}

	ico48 := buildZenDrawIconICO(48)
	dib48 := ico48[icoHeaderSize:]
	hIconBig, _, _ := createIconFromResourceEx.Call(
		uintptr(unsafe.Pointer(&dib48[0])),
		uintptr(len(dib48)),
		1,
		0x00030000,
		48,
		48,
		0,
	)
	if hIconBig != 0 {
		_, _, _ = sendMessageW.Call(hwnd, wmSetIcon, iconBig, hIconBig)
	} else if hIconSmall != 0 {
		_, _, _ = sendMessageW.Call(hwnd, wmSetIcon, iconBig, hIconSmall)
	}
}

func applyDarkTitleBar(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	dwmapi := syscall.NewLazyDLL("dwmapi.dll")
	setAttr := dwmapi.NewProc("DwmSetWindowAttribute")
	if err := setAttr.Find(); err != nil {
		return
	}

	darkMode := int32(1)
	borderColor := colorBorder1E1E1E
	captionColor := colorBg0A0A0A

	_, _, _ = setAttr.Call(hwnd, dwmwaUseImmersiveDarkMode, uintptr(unsafe.Pointer(&darkMode)), unsafe.Sizeof(darkMode))
	_, _, _ = setAttr.Call(hwnd, dwmwaBorderColor, uintptr(unsafe.Pointer(&borderColor)), unsafe.Sizeof(borderColor))
	_, _, _ = setAttr.Call(hwnd, dwmwaCaptionColor, uintptr(unsafe.Pointer(&captionColor)), unsafe.Sizeof(captionColor))
}

func setInitialBackground(hwnd uintptr, colorRef uint32) {
	if hwnd == 0 {
		return
	}
	gdi32 := syscall.NewLazyDLL("gdi32.dll")
	user32 := syscall.NewLazyDLL("user32.dll")
	createSolidBrush := gdi32.NewProc("CreateSolidBrush")
	setClassLongPtr := user32.NewProc("SetClassLongPtrW")
	if createSolidBrush.Find() != nil || setClassLongPtr.Find() != nil {
		return
	}

	brush, _, _ := createSolidBrush.Call(uintptr(colorRef))
	if brush != 0 {
		gclpHbrBackground := -10
		_, _, _ = setClassLongPtr.Call(hwnd, uintptr(gclpHbrBackground), brush)
	}
}

func main() {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Fatalf("listen local server: %v", err)
	}
	defer ln.Close()

	store, err := storage.NewStore(resolveBaseDir())
	if err != nil {
		log.Printf("storage init warning: %v", err)
	}
	srv := &http.Server{Handler: newAssetHandler(store)}
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("asset server error: %v", err)
		}
	}()
	defer srv.Close()

	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		AutoFocus: true,
		WindowOptions: webview2.WindowOptions{
			Title:  "ZenDraw",
			Width:  1280,
			Height: 820,
			Center: true,
		},
	})
	if w == nil {
		log.Fatal("failed to create WebView2 window")
	}
	defer w.Destroy()

	hwnd := uintptr(w.Window())
	setInitialBackground(hwnd, colorBg0A0A0A)
	applyDarkTitleBar(hwnd)
	applyWindowIcon(hwnd)

	w.Init("document.documentElement.style.background = '#0A0A0A';")
	w.Navigate(fmt.Sprintf("http://%s/", ln.Addr().String()))
	w.Run()
}
