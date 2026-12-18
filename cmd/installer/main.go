//go:build windows

package main

import (
	"embed"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows/registry"
)

//go:embed assets/zendraw.exe assets/zendraw.ico
var embeddedAssets embed.FS

const (
	appVersion   = "1.0.0"
	uninstallKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\ZenDraw`

	dwmwaUseImmersiveDarkMode = 20
	dwmwaBorderColor          = 34
	dwmwaCaptionColor         = 35

	colorBg0A0A0A     = uint32(0x000A0A0A)
	colorBorder1E1E1E = uint32(0x001E1E1E)

	wmSetIcon = 0x0080
	iconSmall = 0
	iconBig   = 1
)

type point2D struct {
	x, y float64
}

func buildZenDrawCurvePoints() []point2D {
	pts := make([]point2D, 0, 36)
	pts = append(pts, point2D{18, 19}, point2D{38, 19})

	const steps = 14
	for i := 1; i <= steps; i++ {
		t := float64(i) / steps
		u := 1 - t
		x := u*u*38 + 2*u*t*49.875 + t*t*43
		y := u*u*19 + 2*u*t*19 + t*t*24
		pts = append(pts, point2D{x, y})
	}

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
		bgR, bgG, bgB             = 0x0E, 0x0E, 0x0E
		borderR, borderG, borderB = 0x26, 0x26, 0x26
		inkR, inkG, inkB          = 0xE2, 0xE2, 0xE2
		amberR, amberG, amberB    = 0xD4, 0x9A, 0x6A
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

					minCurveDist := math.MaxFloat64
					for i := 0; i < len(curve)-1; i++ {
						if d := distToSegment(x, y, curve[i], curve[i+1]); d < minCurveDist {
							minCurveDist = d
						}
					}
					if minCurveDist <= 2.1 {
						r, g, b = float64(inkR), float64(inkG), float64(inkB)
					}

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

	binary.LittleEndian.PutUint16(ico[0:2], 0)
	binary.LittleEndian.PutUint16(ico[2:4], 1)
	binary.LittleEndian.PutUint16(ico[4:6], 1)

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

	dib := ico[iconDirSize+dirEntrySize:]
	binary.LittleEndian.PutUint32(dib[0:4], bihSize)
	binary.LittleEndian.PutUint32(dib[4:8], uint32(size))
	binary.LittleEndian.PutUint32(dib[8:12], uint32(size*2))
	binary.LittleEndian.PutUint16(dib[12:14], 1)
	binary.LittleEndian.PutUint16(dib[14:16], 32)
	binary.LittleEndian.PutUint32(dib[16:20], 0)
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

func showMessageBox(text, title string) {
	user32 := syscall.NewLazyDLL("user32.dll")
	messageBoxW := user32.NewProc("MessageBoxW")
	if messageBoxW.Find() != nil {
		return
	}
	textPtr, _ := syscall.UTF16PtrFromString(text)
	titlePtr, _ := syscall.UTF16PtrFromString(title)
	const mbOK = 0x00000000
	const mbIconInformation = 0x00000040
	_, _, _ = messageBoxW.Call(0, uintptr(unsafe.Pointer(textPtr)), uintptr(unsafe.Pointer(titlePtr)), mbOK|mbIconInformation)
}

func resolveLocalAppData() (string, error) {
	if dir := os.Getenv("LOCALAPPDATA"); dir != "" {
		return dir, nil
	}
	return os.UserCacheDir()
}

func resolveAppData() (string, error) {
	if dir := os.Getenv("APPDATA"); dir != "" {
		return dir, nil
	}
	return os.UserConfigDir()
}

func resolveUserProfile() (string, error) {
	if dir := os.Getenv("USERPROFILE"); dir != "" {
		return dir, nil
	}
	return os.UserHomeDir()
}

func resolveInstallDir() (string, error) {
	localAppData, err := resolveLocalAppData()
	if err != nil {
		return "", err
	}
	return filepath.Join(localAppData, "ZenDraw"), nil
}

func killRunningZenDraw() {
	cmd := exec.Command("taskkill", "/IM", "zendraw.exe", "/F")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = cmd.Run()
}

func copyFile(src, dst string, mode os.FileMode) error {
	if strings.EqualFold(filepath.Clean(src), filepath.Clean(dst)) {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	defer out.Close()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Close()
}

func createShortcut(lnkPath, targetPath, workingDir, iconPath, description string) error {
	if err := os.MkdirAll(filepath.Dir(lnkPath), 0o755); err != nil {
		return err
	}
	psScript := `$s = (New-Object -ComObject WScript.Shell).CreateShortcut($env:ZD_LNK); ` +
		`$s.TargetPath = $env:ZD_TARGET; ` +
		`$s.WorkingDirectory = $env:ZD_WORKDIR; ` +
		`$s.IconLocation = $env:ZD_ICON; ` +
		`$s.Description = $env:ZD_DESC; ` +
		`$s.Save()`
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", psScript)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Env = append(os.Environ(),
		"ZD_LNK="+lnkPath,
		"ZD_TARGET="+targetPath,
		"ZD_WORKDIR="+workingDir,
		"ZD_ICON="+iconPath,
		"ZD_DESC="+description,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("create shortcut %s: %w (%s)", lnkPath, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func writeUninstallRegistry(installDir, icoPath, uninstallExe string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, uninstallKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()

	if err := k.SetStringValue("DisplayName", "ZenDraw"); err != nil {
		return err
	}
	if err := k.SetStringValue("DisplayVersion", appVersion); err != nil {
		return err
	}
	if err := k.SetStringValue("Publisher", "ZenDraw"); err != nil {
		return err
	}
	if err := k.SetStringValue("DisplayIcon", icoPath); err != nil {
		return err
	}
	if err := k.SetStringValue("InstallLocation", installDir); err != nil {
		return err
	}
	if err := k.SetStringValue("UninstallString", `"`+uninstallExe+`" --uninstall`); err != nil {
		return err
	}
	if err := k.SetDWordValue("NoModify", 1); err != nil {
		return err
	}
	if err := k.SetDWordValue("NoRepair", 1); err != nil {
		return err
	}
	return nil
}

func performInstall(createDesktop bool) error {
	installDir, err := resolveInstallDir()
	if err != nil {
		return fmt.Errorf("resolve install directory: %w", err)
	}
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		return fmt.Errorf("create install directory: %w", err)
	}

	killRunningZenDraw()

	exeData, err := embeddedAssets.ReadFile("assets/zendraw.exe")
	if err != nil {
		return fmt.Errorf("read embedded zendraw.exe: %w", err)
	}
	icoData, err := embeddedAssets.ReadFile("assets/zendraw.ico")
	if err != nil {
		return fmt.Errorf("read embedded zendraw.ico: %w", err)
	}

	targetExe := filepath.Join(installDir, "zendraw.exe")
	targetIco := filepath.Join(installDir, "zendraw.ico")
	uninstallExe := filepath.Join(installDir, "uninstall.exe")

	if err := os.WriteFile(targetExe, exeData, 0o755); err != nil {
		return fmt.Errorf("write zendraw.exe: %w", err)
	}
	if err := os.WriteFile(targetIco, icoData, 0o644); err != nil {
		return fmt.Errorf("write zendraw.ico: %w", err)
	}

	selfExe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locate setup executable: %w", err)
	}
	if err := copyFile(selfExe, uninstallExe, 0o755); err != nil {
		return fmt.Errorf("copy uninstall.exe: %w", err)
	}

	appData, err := resolveAppData()
	if err != nil {
		return fmt.Errorf("resolve AppData directory: %w", err)
	}
	startMenuShortcut := filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs", "ZenDraw.lnk")
	const shortcutDesc = "Minimalist smooth drawing canvas"
	if err := createShortcut(startMenuShortcut, targetExe, installDir, targetIco, shortcutDesc); err != nil {
		return err
	}

	if createDesktop {
		userProfile, err := resolveUserProfile()
		if err != nil {
			return fmt.Errorf("resolve user profile: %w", err)
		}
		desktopShortcut := filepath.Join(userProfile, "Desktop", "ZenDraw.lnk")
		if err := createShortcut(desktopShortcut, targetExe, installDir, targetIco, shortcutDesc); err != nil {
			return err
		}
	}

	if err := writeUninstallRegistry(installDir, targetIco, uninstallExe); err != nil {
		return fmt.Errorf("write uninstall registry entry: %w", err)
	}
	return nil
}

func runUninstall() {
	killRunningZenDraw()

	installDir, err := resolveInstallDir()
	if err == nil && installDir != "" {
		_ = os.RemoveAll(installDir)
	}

	if appData, err := resolveAppData(); err == nil && appData != "" {
		startMenuShortcut := filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs", "ZenDraw.lnk")
		_ = os.Remove(startMenuShortcut)
	}

	if userProfile, err := resolveUserProfile(); err == nil && userProfile != "" {
		desktopShortcut := filepath.Join(userProfile, "Desktop", "ZenDraw.lnk")
		_ = os.Remove(desktopShortcut)
	}

	if err := registry.DeleteKey(registry.CURRENT_USER, uninstallKey); err != nil && !errors.Is(err, registry.ErrNotExist) {
		log.Printf("registry delete warning: %v", err)
	}

	showMessageBox("ZenDraw has been uninstalled.", "ZenDraw Uninstall")

	// If uninstall.exe was launched from inside installDir, remove the remaining directory after exit.
	if installDir != "" {
		if _, err := os.Stat(installDir); err == nil {
			cmd := exec.Command("cmd", "/c", fmt.Sprintf(`ping 127.0.0.1 -n 2 > nul & rmdir /s /q "%s"`, installDir))
			cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
			_ = cmd.Start()
		}
	}
}

func hasUninstallFlag(args []string) bool {
	for _, arg := range args {
		if arg == "--uninstall" || arg == "-uninstall" {
			return true
		}
	}
	return false
}

const installerHTML = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="UTF-8">
<style>
  * { box-sizing: border-box; }
  html, body {
    margin: 0;
    padding: 0;
    width: 100%;
    height: 100%;
    overflow: hidden;
    background: #0A0A0A;
    color: #E2E2E2;
    font-family: "Segoe UI", -apple-system, BlinkMacSystemFont, sans-serif;
    user-select: none;
    -webkit-user-select: none;
  }
  .wrap {
    height: 100%;
    padding: 22px 26px;
    display: flex;
    flex-direction: column;
    justify-content: space-between;
  }
  .header {
    display: flex;
    align-items: center;
    gap: 14px;
  }
  .logo {
    width: 44px;
    height: 44px;
    flex-shrink: 0;
  }
  .title {
    font-size: 17px;
    font-weight: 600;
    letter-spacing: -0.01em;
    color: #E2E2E2;
    margin: 0;
  }
  .subtitle {
    font-size: 12px;
    color: #888888;
    margin: 3px 0 0 0;
  }
  .card {
    background: #141414;
    border: 1px solid #222222;
    border-radius: 10px;
    padding: 13px 15px;
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
  .path-label {
    font-size: 11px;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: #777777;
    margin-bottom: 4px;
  }
  .path-value {
    font-family: "Cascadia Mono", "Consolas", monospace;
    font-size: 12.5px;
    color: #E2E2E2;
    background: #0E0E0E;
    border: 1px solid #1E1E1E;
    border-radius: 6px;
    padding: 7px 10px;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .checkbox-row {
    display: flex;
    align-items: center;
    gap: 9px;
    font-size: 13px;
    color: #E2E2E2;
    cursor: pointer;
  }
  .checkbox-row input[type="checkbox"] {
    width: 15px;
    height: 15px;
    accent-color: #D49A6A;
    cursor: pointer;
    margin: 0;
  }
  .status {
    min-height: 18px;
    font-size: 12px;
    color: #888888;
    display: flex;
    align-items: center;
  }
  .status.ok { color: #D49A6A; }
  .status.err { color: #E57373; }
  .actions {
    display: flex;
    justify-content: flex-end;
    gap: 10px;
  }
  button {
    appearance: none;
    border: none;
    border-radius: 8px;
    padding: 9px 18px;
    font-size: 13px;
    font-weight: 600;
    cursor: pointer;
    transition: opacity 0.15s ease, transform 0.08s ease;
  }
  button:active:not(:disabled) {
    transform: translateY(1px);
  }
  button:disabled {
    opacity: 0.55;
    cursor: default;
  }
  .btn-primary {
    background: #D49A6A;
    color: #0A0A0A;
  }
  .btn-primary:hover:not(:disabled) {
    opacity: 0.92;
  }
  .hidden { display: none; }
</style>
</head>
<body>
  <div class="wrap">
    <div class="header">
      <svg class="logo" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" fill="none">
        <rect x="1.5" y="1.5" width="61" height="61" rx="15" fill="#0E0E0E" stroke="#262626" stroke-width="1.5"/>
        <path d="M 18 19 L 38 19 Q 49.875 19 43 24 L 21 40 Q 14.125 45 26 45 L 46 45" stroke="#E2E2E2" stroke-width="4.2" stroke-linecap="round" stroke-linejoin="round"/>
        <circle cx="18" cy="19" r="4.5" fill="#D49A6A" stroke="#0E0E0E" stroke-width="1.6"/>
        <circle cx="46" cy="45" r="4.5" fill="#D49A6A" stroke="#0E0E0E" stroke-width="1.6"/>
      </svg>
      <div>
        <h1 class="title">ZenDraw Setup v1.0.0</h1>
        <p class="subtitle">Minimalist smooth drawing canvas</p>
      </div>
    </div>

    <div class="card">
      <div>
        <div class="path-label">Install Directory</div>
        <div class="path-value">%LOCALAPPDATA%\ZenDraw</div>
      </div>
      <label class="checkbox-row">
        <input type="checkbox" id="desktopShortcut" checked>
        <span>Create Desktop shortcut</span>
      </label>
    </div>

    <div id="status" class="status">Ready to install.</div>

    <div class="actions">
      <button id="installBtn" class="btn-primary">Install ZenDraw</button>
      <button id="launchBtn" class="btn-primary hidden">Launch ZenDraw</button>
    </div>
  </div>

  <script>
    const installBtn = document.getElementById('installBtn');
    const launchBtn = document.getElementById('launchBtn');
    const desktopCheckbox = document.getElementById('desktopShortcut');
    const statusEl = document.getElementById('status');

    installBtn.addEventListener('click', async () => {
      installBtn.disabled = true;
      installBtn.textContent = 'Installing...';
      desktopCheckbox.disabled = true;
      statusEl.className = 'status';
      statusEl.textContent = 'Installing ZenDraw...';

      try {
        const errMsg = await window.doInstall(desktopCheckbox.checked);
        if (errMsg) {
          statusEl.className = 'status err';
          statusEl.textContent = errMsg;
          installBtn.disabled = false;
          installBtn.textContent = 'Install ZenDraw';
          desktopCheckbox.disabled = false;
          return;
        }
        statusEl.className = 'status ok';
        statusEl.textContent = 'ZenDraw installed successfully.';
        installBtn.classList.add('hidden');
        launchBtn.classList.remove('hidden');
      } catch (e) {
        statusEl.className = 'status err';
        statusEl.textContent = String(e || 'Installation failed');
        installBtn.disabled = false;
        installBtn.textContent = 'Install ZenDraw';
        desktopCheckbox.disabled = false;
      }
    });

    launchBtn.addEventListener('click', async () => {
      launchBtn.disabled = true;
      await window.launchAndClose();
    });
  </script>
</body>
</html>`

func main() {
	if hasUninstallFlag(os.Args[1:]) {
		runUninstall()
		return
	}

	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		AutoFocus: true,
		WindowOptions: webview2.WindowOptions{
			Title:  "ZenDraw Setup",
			Width:  460,
			Height: 340,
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

	if err := w.Bind("doInstall", func(createDesktop bool) string {
		if err := performInstall(createDesktop); err != nil {
			return err.Error()
		}
		return ""
	}); err != nil {
		log.Fatalf("bind doInstall: %v", err)
	}

	if err := w.Bind("launchAndClose", func() {
		if installDir, err := resolveInstallDir(); err == nil {
			cmd := exec.Command(filepath.Join(installDir, "zendraw.exe"))
			_ = cmd.Start()
		}
		w.Terminate()
	}); err != nil {
		log.Fatalf("bind launchAndClose: %v", err)
	}

	w.Init("document.documentElement.style.background = '#0A0A0A';")
	w.SetHtml(installerHTML)
	w.Run()
}
