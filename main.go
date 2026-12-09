package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"math/rand"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
	"unsafe"

	"github.com/lxn/win"
	"golang.org/x/sys/windows"
)

//go:embed offsets.json
var embeddedOffsets []byte

//go:embed hit.wav
var embeddedHitSound []byte

const githubRepo = "bxiefr/mesnevi_external"

var (
	currentVersion = "dev"
	buildStamp     = "0"
)

var stampRe = regexp.MustCompile(`BuildStamp:\s*(\d+)`)

type GitHubRelease struct {
	TagName string `json:"tag_name"`
	Body    string `json:"body"`
	Assets  []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

type Matrix [4][4]float32

type Vector3 struct {
	X float32
	Y float32
	Z float32
}

func (v Vector3) Dist(other Vector3) float32 {
	return float32(math.Abs(float64(v.X-other.X)) + math.Abs(float64(v.Y-other.Y)) + math.Abs(float64(v.Z-other.Z)))
}

type Vector2 struct {
	X float32
	Y float32
}

type Rectangle struct {
	Top    float32
	Left   float32
	Right  float32
	Bottom float32
}

type Entity struct {
	Health   int32
	Armor    int32
	Team     int32
	Name     string
	Position Vector2
	Bones    map[string]Vector2
	HeadPos  Vector3
	Distance float32
	Rect     Rectangle
	Offscreen    bool
	OffscreenPos Vector2
}

type Offset struct {
	DwViewMatrix           uintptr `json:"dwViewMatrix"`
	DwLocalPlayerPawn      uintptr `json:"dwLocalPlayerPawn"`
	DwEntityList           uintptr `json:"dwEntityList"`
	DwPlantedC4            uintptr `json:"dwPlantedC4"`
	DwGlobalVars           uintptr `json:"dwGlobalVars"`
	M_hPlayerPawn          uintptr `json:"m_hPlayerPawn"`
	M_iHealth              uintptr `json:"m_iHealth"`
	M_lifeState            uintptr `json:"m_lifeState"`
	M_iTeamNum             uintptr `json:"m_iTeamNum"`
	M_vOldOrigin           uintptr `json:"m_vOldOrigin"`
	M_pGameSceneNode       uintptr `json:"m_pGameSceneNode"`
	M_modelState           uintptr `json:"m_modelState"`
	M_boneArray            uintptr `json:"m_boneArray"`
	M_nodeToWorld          uintptr `json:"m_nodeToWorld"`
	M_sSanitizedPlayerName uintptr `json:"m_sSanitizedPlayerName"`
	M_ArmorValue           uintptr `json:"m_ArmorValue"`
	M_pBulletServices      uintptr `json:"m_pBulletServices"`
	M_totalHitsOnServer    uintptr `json:"m_totalHitsOnServer"`
	M_flC4Blow             uintptr `json:"m_flC4Blow"`
	M_pObserverServices    uintptr `json:"m_pObserverServices"`
	M_hObserverTarget      uintptr `json:"m_hObserverTarget"`
	M_flFlashDuration      uintptr `json:"m_flFlashDuration"`
	M_flFlashMaxAlpha      uintptr `json:"m_flFlashMaxAlpha"`
	M_hPawn                uintptr `json:"m_hPawn"`
}

type Config struct {
	TeamCheck           bool   `json:"teamCheck"`
	HeadCircle          bool   `json:"headCircle"`
	SkeletonRendering   bool   `json:"skeletonRendering"`
	BoxRendering        bool   `json:"boxRendering"`
	NameRendering       bool   `json:"nameRendering"`
	HealthBarRendering  bool   `json:"healthBarRendering"`
	ArmorBarRendering   bool   `json:"armorBarRendering"`
	HealthTextRendering bool   `json:"healthTextRendering"`
	DistanceRendering   bool   `json:"distanceRendering"`
	HitmarkerRendering  bool   `json:"hitmarkerRendering"`
	HitSoundRendering   bool   `json:"hitSoundRendering"`
	BombTimerRendering  bool   `json:"bombTimerRendering"`
	SpectatorListRendering bool   `json:"spectatorListRendering"`
	ArrowRendering      bool   `json:"arrowRendering"`
	AntiOBS             bool   `json:"antiOBS"`
	SkeletonColorIndex  int    `json:"skeletonColorIndex"`
	MenuLang            string `json:"menuLang"`
	NewYearTheme        bool `json:"newYearTheme"`
}

type snowflake struct {
	x     float32
	y     float32
	speed float32
	drift float32
	size  int32
}

var (
	menuLang                   string = "tr"
	newYearTheme               bool
	snowflakes                 []snowflake
	colorNamesTR               = []string{"MAVİ", "YEŞİL", "KIRMIZI", "SARI", "MOR", "TURKUAZ", "BEYAZ"}
	colorNamesEN               = []string{"BLUE", "GREEN", "RED", "YELLOW", "PURPLE", "CYAN", "WHITE"}
	cachedScreenWidth          float32
	cachedScreenHeight         float32
	wasFocused                 bool
	user32                     = windows.NewLazySystemDLL("user32.dll")
	getForegroundWindow        = user32.NewProc("GetForegroundWindow")
	gdi32                      = windows.NewLazySystemDLL("gdi32.dll")
	kernel32                   = windows.NewLazySystemDLL("kernel32.dll")
	setPriorityClass           = kernel32.NewProc("SetPriorityClass")
	winmm                      = windows.NewLazySystemDLL("winmm.dll")
	getSystemMetrics           = user32.NewProc("GetSystemMetrics")
	setLayeredWindowAttributes = user32.NewProc("SetLayeredWindowAttributes")
	setWindowDisplayAffinity   = user32.NewProc("SetWindowDisplayAffinity")
	showCursor                 = user32.NewProc("ShowCursor")
	setTextAlign               = gdi32.NewProc("SetTextAlign")
	createFont                 = gdi32.NewProc("CreateFontW")
	createCompatibleDC         = gdi32.NewProc("CreateCompatibleDC")
	createSolidBrush           = gdi32.NewProc("CreateSolidBrush")
	createPen                  = gdi32.NewProc("CreatePen")
	selectObject               = gdi32.NewProc("SelectObject")
	deleteObject               = gdi32.NewProc("DeleteObject")
	rectangleProc              = gdi32.NewProc("Rectangle")
	textOutProc                = gdi32.NewProc("TextOutW")
	setBkMode                  = gdi32.NewProc("SetBkMode")
	setTextColor               = gdi32.NewProc("SetTextColor")
	gdiFlush                   = gdi32.NewProc("GdiFlush")
	GetAsyncKeyState           = user32.NewProc("GetAsyncKeyState")
	beepProc                   = kernel32.NewProc("Beep")
	playSoundProc              = winmm.NewProc("PlaySoundW")
	fillRectProc               = user32.NewProc("FillRect")
	kernel32Proc               = windows.NewLazySystemDLL("kernel32.dll")
	getStdHandleProc           = kernel32Proc.NewProc("GetStdHandle")
	getConsoleModeProc         = kernel32Proc.NewProc("GetConsoleMode")
	setConsoleModeProc         = kernel32Proc.NewProc("SetConsoleMode")
	getTextExtentPoint32       = gdi32.NewProc("GetTextExtentPoint32W")
	memhdc                     win.HDC
	memBitmap                  win.HBITMAP
	oldMemBitmap               uintptr
	deleteDC                   = gdi32.NewProc("DeleteDC")
	globalHDC                  win.HDC
	globalFont                 uintptr
	globalProcHandle           windows.Handle
	setWindowPosProc           = user32.NewProc("SetWindowPos")
	healthPens                 [101]uintptr
	rgbPens                    [360]uintptr
	penPoolsLoaded             bool
	flashTrackActive           bool
	flashTrackStart            time.Time
	flashTrackTotal            float32
	lastFlashRaw               float32
	overlayHidden              bool
)

const (
	stdOutputHandle              = uintptr(^uint32(0) - 10)
	enableVirtualTerminalProcess = 0x0004
	SND_FILENAME                 = 0x00020000
	SND_ASYNC                    = 0x0001
	SND_NODEFAULT                = 0x0002
)

func enableConsoleColors() {
	hOut, _, _ := getStdHandleProc.Call(stdOutputHandle)
	if hOut == 0 || hOut == uintptr(windows.InvalidHandle) {
		return
	}
	var mode uint32
	ret, _, _ := getConsoleModeProc.Call(hOut, uintptr(unsafe.Pointer(&mode)))
	if ret != 0 {
		setConsoleModeProc.Call(hOut, uintptr(mode|enableVirtualTerminalProcess))
	}
}

func consoleText(tr, en string) string {
	if menuLang == "en" {
		return en
	}
	return tr
}

func printColored(colorCode, msg string) {
	fmt.Printf("%s%s\x1b[0m", colorCode, msg)
}

var (
	teamCheck           bool    = true
	headCircle          bool    = true
	skeletonRendering   bool    = true
	boxRendering        bool    = true
	nameRendering       bool    = true
	healthBarRendering  bool    = true
	armorBarRendering   bool    = true
	healthTextRendering bool    = true
	distanceRendering   bool    = true
	hitmarkerRendering  bool    = true
	hitSoundRendering   bool    = true
	bombTimerRendering  bool    = true
	spectatorListRendering bool = true
	arrowRendering      bool = true
	menuOpen            bool    = true
	frameDelay          uint32  = 15
	currentHue          float64 = 0

	lastHits      int32 = -1
	lastHitTime   time.Time
	cachedHitPath string

	lastPlantedC4 uintptr
	bombPlantTime time.Time
)

const (
	wdaNone               = uintptr(0x00000000)
	wdaExcludeFromCapture = uintptr(0x00000011)
)

var (
	antiOBS    bool = true
	globalHWND win.HWND
)

var (
	bgBrush            uintptr
	outlinePen         uintptr
	armorPen           uintptr
	hitmarkerPen       uintptr
	skeletonColor      uintptr
	skeletonColorIndex int

	colorNames = []string{"MAVİ", "YEŞİL", "KIRMIZI", "SARI", "MOR", "TURKUAZ"}
	themePens  []uintptr
)

func init() {
	runtime.LockOSThread()
	debug.SetGCPercent(200)
	cachedHitPath = extractEmbeddedHitSound()
	loadConfig()
}

func checkForUpdates() {
	if exe, err := os.Executable(); err == nil {
		_ = os.Remove(exe + ".old")
	}
	if currentVersion == "dev" {
		return
	}

	apiURL := fmt.Sprintf("https://api.github.com/repos/%s/releases/tags/%s", githubRepo, currentVersion)

	req, err := http.NewRequest(http.MethodGet, apiURL, nil)
	if err != nil {
		return
	}
	req.Header.Set("User-Agent", "mesnevi-updater")

	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return
	}

	var release GitHubRelease
	if err := json.NewDecoder(resp.Body).Decode(&release); err != nil {
		return
	}

	m := stampRe.FindStringSubmatch(release.Body)
	if m == nil {
		return
	}

	remoteStamp, err1 := strconv.ParseInt(m[1], 10, 64)
	localStamp, err2 := strconv.ParseInt(buildStamp, 10, 64)
	if err1 != nil || err2 != nil {
		return
	}

	remoteTimeStr := time.Unix(remoteStamp, 0).Format("2006-01-02 15:04:05")
	localTimeStr := time.Unix(localStamp, 0).Format("2006-01-02 15:04:05")

	fmt.Printf(consoleText(
		"\x1b[36m[DEBUG] Remote BuildStamp: %d (%s)\x1b[0m\n",
		"\x1b[36m[DEBUG] Remote BuildStamp: %d (%s)\x1b[0m\n",
	), remoteStamp, remoteTimeStr)

	fmt.Printf(consoleText(
		"\x1b[36m[DEBUG] Local  BuildStamp: %d (%s)\x1b[0m\n\n",
		"\x1b[36m[DEBUG] Local  BuildStamp: %d (%s)\x1b[0m\n\n",
	), localStamp, localTimeStr)

	if remoteStamp <= localStamp {
		fmt.Print(consoleText(
			"\x1b[32m[*] Güncel. Başlatılıyor...\x1b[0m\n",
			"\x1b[32m[*] Up to date. Starting...\x1b[0m\n",
		))
		return
	}

	shortTimeStr := time.Unix(remoteStamp, 0).Format("2006-01-02 15:04")
	fmt.Printf(consoleText(
		"\x1b[33m[!] Yeni build bulundu (%s). Güncellemek ister misin? [Y/N]: \x1b[0m",
		"\x1b[33m[!] New build found (%s). Do you want to update? [Y/N]: \x1b[0m",
	), shortTimeStr)

	var choice string
	_, _ = fmt.Scanln(&choice)
	choice = strings.TrimSpace(strings.ToUpper(choice))

	if choice != "Y" && choice != "EVET" && choice != "YES" {
		fmt.Print(consoleText(
			"\x1b[33m[*] Güncelleme atlandı. Başlatılıyor...\x1b[0m\n",
			"\x1b[33m[*] Update skipped. Starting...\x1b[0m\n",
		))
		return
	}

	for _, asset := range release.Assets {
		name := strings.ToLower(asset.Name)
		if strings.HasPrefix(name, "mesnevi") && strings.HasSuffix(name, ".exe") {
			fmt.Print(consoleText(
				"\x1b[36m[*] Güncelleme indiriliyor...\x1b[0m\n",
				"\x1b[36m[*] Downloading update...\x1b[0m\n",
			))
			downloadAndUpdate(asset.BrowserDownloadURL)
			return
		}
	}

	fmt.Print(consoleText(
		"\x1b[31m[-] Release içinde indirilecek .exe bulunamadı.\x1b[0m\n",
		"\x1b[31m[-] No .exe asset found in the release.\x1b[0m\n",
	))
}

func verifyDownloadedFile(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.Size() <= 0 {
		return fmt.Errorf("downloaded file is empty")
	}
	return nil
}

func startUpdatedProcess(exePath string) error {
	cmd := exec.Command(exePath, os.Args[1:]...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Start()
}

func downloadAndUpdate(downloadURL string) {
	exePath, err := os.Executable()
	if err != nil {
		fmt.Println("[-] Exe yolu alınamadı:", err)
		return
	}
	if resolved, evalErr := filepath.EvalSymlinks(exePath); evalErr == nil {
		exePath = resolved
	}

	tmpPath := exePath + ".new"
	oldPath := exePath + ".old"

	req, err := http.NewRequest(http.MethodGet, downloadURL, nil)
	if err != nil {
		fmt.Println("[-] İstek oluşturulamadı:", err)
		return
	}
	req.Header.Set("User-Agent", "mesnevi-updater")

	client := &http.Client{Timeout: 2 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		fmt.Println("[-] İndirme hatası:", err)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		fmt.Println("[-] İndirme başarısız, HTTP:", resp.StatusCode)
		return
	}

	out, err := os.Create(tmpPath)
	if err != nil {
		fmt.Println("[-] Geçici dosya oluşturulamadı:", err)
		return
	}

	_, copyErr := io.Copy(out, resp.Body)
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(tmpPath)
		fmt.Println("[-] Dosya yazma hatası:", copyErr)
		return
	}

	if err := verifyDownloadedFile(tmpPath); err != nil {
		_ = os.Remove(tmpPath)
		fmt.Println("[-] İndirilen dosya geçersiz:", err)
		return
	}

	_ = os.Remove(oldPath)
	if err := os.Rename(exePath, oldPath); err != nil {
		_ = os.Remove(tmpPath)
		fmt.Println("[-] Eski exe yeniden adlandırılamadı:", err)
		return
	}

	if err := os.Rename(tmpPath, exePath); err != nil {
		_ = os.Rename(oldPath, exePath)
		_ = os.Remove(tmpPath)
		fmt.Println("[-] Yeni exe yerine konamadı:", err)
		return
	}

	fmt.Println("[+] Güncellendi, yeniden başlatılıyor...")

	if err := startUpdatedProcess(exePath); err != nil {
		fmt.Println("[-] Yeni sürüm başlatılamadı:", err)
		_ = os.Remove(exePath)
		_ = os.Rename(oldPath, exePath)
		return
	}

	os.Exit(0)
}

func getConfigPath() string {
	exeDir, err := os.Executable()
	if err != nil {
		return "config.json"
	}
	return filepath.Join(filepath.Dir(exeDir), "config.json")
}

func maxThemeColorCount() int {
	if len(themePens) > 0 {
		return len(themePens)
	}
	return len(colorNamesTR)
}

func normalizeConfigValues() {
	maxColors := maxThemeColorCount()
	if maxColors <= 0 {
		skeletonColorIndex = 0
	} else if skeletonColorIndex < 0 || skeletonColorIndex >= maxColors {
		skeletonColorIndex = 0
	}
	if len(themePens) > 0 {
		skeletonColor = themePens[skeletonColorIndex]
	}
	if menuLang != "tr" && menuLang != "en" {
		menuLang = "tr"
	}
}

func saveConfig() {
	normalizeConfigValues()

	cfg := Config{
		TeamCheck:           teamCheck,
		HeadCircle:          headCircle,
		SkeletonRendering:   skeletonRendering,
		BoxRendering:        boxRendering,
		NameRendering:       nameRendering,
		HealthBarRendering:  healthBarRendering,
		ArmorBarRendering:   armorBarRendering,
		HealthTextRendering: healthTextRendering,
		DistanceRendering:   distanceRendering,
		HitmarkerRendering:  hitmarkerRendering,
		HitSoundRendering:   hitSoundRendering,
		BombTimerRendering:  bombTimerRendering,
		ArrowRendering:      arrowRendering,
		SpectatorListRendering: spectatorListRendering,
		AntiOBS:             antiOBS,
		SkeletonColorIndex:  skeletonColorIndex,
		MenuLang:            menuLang,
	}

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return
	}

	targetPath := getConfigPath()
	tmpPath := targetPath + ".tmp"

	if err := os.WriteFile(tmpPath, data, 0644); err != nil {
		return
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		_ = os.Remove(tmpPath)
		_ = os.WriteFile(targetPath, data, 0644)
	}
}

func loadConfig() {
	filePath := getConfigPath()
	data, err := os.ReadFile(filePath)
	if err != nil {
		normalizeConfigValues()
		return
	}

	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		resetToDefault(false)
		normalizeConfigValues()
		saveConfig()
		return
	}

	teamCheck = cfg.TeamCheck
	headCircle = cfg.HeadCircle
	skeletonRendering = cfg.SkeletonRendering
	boxRendering = cfg.BoxRendering
	nameRendering = cfg.NameRendering
	healthBarRendering = cfg.HealthBarRendering
	armorBarRendering = cfg.ArmorBarRendering
	healthTextRendering = cfg.HealthTextRendering
	distanceRendering = cfg.DistanceRendering
	hitmarkerRendering = cfg.HitmarkerRendering
	hitSoundRendering = cfg.HitSoundRendering
	bombTimerRendering = cfg.BombTimerRendering
	spectatorListRendering = cfg.SpectatorListRendering
	arrowRendering = cfg.ArrowRendering
	antiOBS = cfg.AntiOBS
	skeletonColorIndex = cfg.SkeletonColorIndex
	menuLang = cfg.MenuLang

	normalizeConfigValues()
}

func resetToDefault(persist bool) {
	teamCheck = true
	headCircle = true
	skeletonRendering = true
	boxRendering = true
	nameRendering = true
	healthBarRendering = true
	armorBarRendering = true
	healthTextRendering = true
	distanceRendering = true
	hitmarkerRendering = true
	hitSoundRendering = true
	bombTimerRendering = true
	spectatorListRendering = true
	arrowRendering= true
	antiOBS = true
	newYearTheme = false
	skeletonColorIndex = 0
	if len(themePens) > 0 {
		skeletonColor = themePens[0]
	}
	if menuLang != "tr" && menuLang != "en" {
		menuLang = "tr"
	}
	if persist {
		saveConfig()
	}
}

func toggleMenuLang() {
	if menuLang == "en" {
		menuLang = "tr"
	} else {
		menuLang = "en"
	}
}

func getCurrentColorName() string {
	list := colorNamesTR
	if menuLang == "en" {
		list = colorNamesEN
	}
	if skeletonColorIndex < 0 || skeletonColorIndex >= len(list) {
		return list[0]
	}
	return list[skeletonColorIndex]
}

func getMenuAccentColor() win.COLORREF {
	if newYearTheme {
		return win.RGB(225, 45, 55)
	}
	return win.RGB(0, 180, 255)
}

func getMenuBorderColor() win.COLORREF {
	if newYearTheme {
		return win.RGB(45, 195, 105)
	}
	return win.RGB(70, 75, 90)
}

func getMenuTitleText(isEN bool) string {
	if newYearTheme {
		if isEN {
			return "MESNEVI EXTERNAL | 2027"
		}
		return "MESNEVI EXTERNAL | 2027 YILBASI"
	}
	return "MESNEVI EXTERNAL"
}

func getThemeLabel(isEN bool) string {
	if newYearTheme {
		if isEN {
			return "2027 NY"
		}
		return "2027 YILBASI"
	}
	return "NORMAL"
}

func drawNewYearSnow(hdc win.HDC, screenW, screenH int32) {
	if !newYearTheme || screenW <= 0 || screenH <= 0 {
		return
	}
	if len(snowflakes) == 0 {
		snowflakes = make([]snowflake, 28)
		for i := range snowflakes {
			snowflakes[i] = snowflake{
				x:     float32((i * 73) % int(screenW)),
				y:     float32((i * 59) % int(screenH)),
				speed: float32(1.2 + float64(i%4)*0.45),
				drift: float32(float64((i%5)-2) * 0.35),
				size:  int32(2 + (i % 2)),
			}
		}
	}
	brush, _, _ := createSolidBrush.Call(uintptr(win.RGB(245, 248, 255)))
	fillRectProc := user32.NewProc("FillRect")
	for i := range snowflakes {
		snowflakes[i].y += snowflakes[i].speed
		snowflakes[i].x += snowflakes[i].drift
		if snowflakes[i].y > float32(screenH) {
			snowflakes[i].y = -5
			snowflakes[i].x = float32((i * 97 + int(snowflakes[i].y)) % int(screenW))
		}
		if snowflakes[i].x < 0 {
			snowflakes[i].x = float32(screenW)
		} else if snowflakes[i].x > float32(screenW) {
			snowflakes[i].x = 0
		}
		rect := win.RECT{
			Left:   int32(snowflakes[i].x),
			Top:    int32(snowflakes[i].y),
			Right:  int32(snowflakes[i].x) + snowflakes[i].size,
			Bottom: int32(snowflakes[i].y) + snowflakes[i].size,
		}
		fillRectProc.Call(uintptr(hdc), uintptr(unsafe.Pointer(&rect)), brush)
	}
	deleteObject.Call(brush)
}

func toggleOverlayVisibility() {
	overlayHidden = !overlayHidden
}

func getStatusLabel(active bool) string {
	if menuLang == "en" {
		if active {
			return "[ ON ]"
		}
		return "[ OFF ]"
	}
	if active {
		return "[ AÇIK ]"
	}
	return "[ KAPALI ]"
}

func extractEmbeddedHitSound() string {
	tmpPath := filepath.Join(os.TempDir(), "mesnevi_hit.wav")
	if _, err := os.Stat(tmpPath); os.IsNotExist(err) {
		_ = os.WriteFile(tmpPath, embeddedHitSound, 0644)
	}
	return tmpPath
}

func generateRandomString(length int) string {
	const charset = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, length)
	for i := range b {
		b[i] = charset[rng.Intn(len(charset))]
	}
	return string(b)
}

func hsvToRGB(h, s, v float64) (byte, byte, byte) {
	c := v * s
	x := c * (1 - math.Abs(math.Mod(h/60.0, 2)-1))
	m := v - c
	var r1, g1, b1 float64
	switch {
	case 0 <= h && h < 60:
		r1, g1, b1 = c, x, 0
	case 60 <= h && h < 120:
		r1, g1, b1 = x, c, 0
	case 120 <= h && h < 180:
		r1, g1, b1 = 0, c, x
	case 180 <= h && h < 240:
		r1, g1, b1 = 0, x, c
	case 240 <= h && h < 300:
		r1, g1, b1 = x, 0, c
	default:
		r1, g1, b1 = c, 0, x
	}
	return byte((r1 + m) * 255), byte((g1 + m) * 255), byte((b1 + m) * 255)
}

func playBeep(enabled bool) {
	if enabled {
		beepProc.Call(800, 100)
	} else {
		beepProc.Call(400, 100)
	}
}

func playHitSound() {
	if cachedHitPath == "" {
		return
	}
	soundPath, _ := windows.UTF16PtrFromString(cachedHitPath)
	playSoundProc.Call(uintptr(unsafe.Pointer(soundPath)), 0, uintptr(SND_FILENAME|SND_ASYNC|SND_NODEFAULT))
}

func logAndSleep(message string, err error) {
	log.Printf("%s: %v\n", message, err)
	time.Sleep(5 * time.Second)
}

var rng = rand.New(rand.NewSource(time.Now().UnixNano()))

func drawUTF16Text(hdc win.HDC, x, y int32, text string) {
	u16, _ := windows.UTF16FromString(text)
	if len(u16) <= 1 {
		return
	}
	textOutProc.Call(
		uintptr(hdc),
		uintptr(x),
		uintptr(y),
		uintptr(unsafe.Pointer(&u16[0])),
		uintptr(len(u16)-1),
	)
}

func randomRange(minVal, maxVal int) int {
	if maxVal <= minVal {
		return minVal
	}
	return minVal + rng.Intn(maxVal-minVal+1)
}

var (
	lastProcessCheck time.Time
	cachedCS2PID     uint32
)

func getCachedCS2PID() (uint32, error) {
	if cachedCS2PID != 0 && time.Since(lastProcessCheck) < time.Second {
		return cachedCS2PID, nil
	}
	lastProcessCheck = time.Now()
	pid, err := findProcessId("cs2.exe")
	if err != nil || pid <= 0 {
		cachedCS2PID = 0
		return 0, err
	}
	uPid := uint32(pid)
	cachedCS2PID = uPid
	return uPid, nil
}

func resetCachedCS2PID() {
	cachedCS2PID = 0
	lastProcessCheck = time.Time{}
}

func restartCurrentExecutable(exePath string) error {
	cmd := exec.Command(exePath, os.Args[1:]...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	return cmd.Start()
}

func saveDownloadedBinary(tempPath, targetPath string, data []byte) error {
	if len(data) == 0 {
		return fmt.Errorf("empty binary payload")
	}
	if err := os.WriteFile(tempPath, data, 0o755); err != nil {
		return err
	}
	if err := os.Rename(tempPath, targetPath); err != nil {
		_ = os.Remove(tempPath)
		return err
	}
	return nil
}

func worldToScreen(viewMatrix Matrix, position Vector3) (float32, float32) {
	var screenX float32
	var screenY float32
	screenX = viewMatrix[0][0]*position.X + viewMatrix[0][1]*position.Y + viewMatrix[0][2]*position.Z + viewMatrix[0][3]
	screenY = viewMatrix[1][0]*position.X + viewMatrix[1][1]*position.Y + viewMatrix[1][2]*position.Z + viewMatrix[1][3]
	w := viewMatrix[3][0]*position.X + viewMatrix[3][1]*position.Y + viewMatrix[3][2]*position.Z + viewMatrix[3][3]
	if w < 0.01 {
		return -1, -1
	}
	invw := 1.0 / w
	screenX *= invw
	screenY *= invw
	x := cachedScreenWidth / 2
	y := cachedScreenHeight / 2
	x += 0.5 * screenX * cachedScreenWidth + 0.5
	y -= 0.5 * screenY * cachedScreenHeight + 0.5
	return x, y
}

func worldToScreenOffscreen(viewMatrix Matrix, position Vector3) (float32, float32) {
	screenX := viewMatrix[0][0]*position.X + viewMatrix[0][1]*position.Y + viewMatrix[0][2]*position.Z + viewMatrix[0][3]
	screenY := viewMatrix[1][0]*position.X + viewMatrix[1][1]*position.Y + viewMatrix[1][2]*position.Z + viewMatrix[1][3]
	w := viewMatrix[3][0]*position.X + viewMatrix[3][1]*position.Y + viewMatrix[3][2]*position.Z + viewMatrix[3][3]

	if math.Abs(float64(w)) < 0.0001 {
		return cachedScreenWidth * 0.5, cachedScreenHeight * 0.5
	}

	invw := 1.0 / w
	nx := screenX * invw
	ny := screenY * invw

	if w < 0 {
		nx = -nx
		ny = -ny
	}

	x := cachedScreenWidth*0.5 + 0.5*nx*cachedScreenWidth
	y := cachedScreenHeight*0.5 - 0.5*ny*cachedScreenHeight
	return x, y
}

func getOffsets() Offset {
	var offsets Offset
	err := json.Unmarshal(embeddedOffsets, &offsets)
	if err != nil {
		fmt.Println("Error decoding embedded offsets JSON:", err)
		return offsets
	}
	return offsets
}

func isValidPtr(ptr uintptr) bool {
	return ptr >= 0x10000 && ptr <= 0x7FFFFFFFFFFF
}

func isFinite32(v float32) bool {
	f := float64(v)
	return !math.IsNaN(f) && !math.IsInf(f, 0)
}

func getEntitiesInfo(procHandle windows.Handle, clientDll uintptr, screenWidth uintptr, screenHeight uintptr, offsets Offset) []Entity {
	var entityList uintptr
	var entities []Entity
	err := read(procHandle, clientDll+offsets.DwEntityList, &entityList)
	if err != nil {
		return entities
	}
	var (
		localPlayerP           uintptr
		localPlayerGameScene   uintptr
		localPlayerSceneOrigin Vector3
		localTeam              int32
		listEntry              uintptr
		gameScene              uintptr
		entityController       uintptr
		entityControllerPawn   uintptr
		entityPawn             uintptr
		entityNameAddress      uintptr
		entityBoneArray        uintptr
		entityTeam             int32
		entityHealth           int32
		entityArmor            int32
		entityLifeState        int32
		entityName             string
		sanitizedNameStr       string
		entityOrigin           Vector3
		viewMatrix             Matrix
	)
	bones := map[string]int{
		"head":        6,
		"neck_0":      5,
		"spine_1":     4,
		"spine_2":     2,
		"pelvis":      0,
		"arm_upper_L": 8,
		"arm_lower_L": 9,
		"hand_L":      10,
		"arm_upper_R": 13,
		"arm_lower_R": 14,
		"hand_R":      15,
		"leg_upper_L": 22,
		"leg_lower_L": 23,
		"ankle_L":     24,
		"leg_upper_R": 25,
		"leg_lower_R": 26,
		"ankle_R":     27,
	}
	var (
		currentBone      Vector3
		entityHead       Vector3
		entityHeadTop    Vector3
		entityHeadBottom Vector3
	)

	err = read(procHandle, clientDll+offsets.DwLocalPlayerPawn, &localPlayerP)
	if err != nil || !isValidPtr(localPlayerP) {
		return entities
	}

	if hitmarkerRendering || hitSoundRendering {
		var bulletServices uintptr
		var totalHits int32
		err = read(procHandle, localPlayerP+offsets.M_pBulletServices, &bulletServices)
		if err == nil && isValidPtr(bulletServices) {
			err = read(procHandle, bulletServices+offsets.M_totalHitsOnServer, &totalHits)
			if err == nil {
				if lastHits == -1 {
					lastHits = totalHits
				} else if totalHits > lastHits {
					if hitmarkerRendering {
						lastHitTime = time.Now()
					}
					if hitSoundRendering {
						go playHitSound()
					}
					lastHits = totalHits
				} else if totalHits < lastHits {
					lastHits = totalHits
				}
			}
		}
	}

	err = read(procHandle, localPlayerP+offsets.M_pGameSceneNode, &localPlayerGameScene)
	if err != nil || !isValidPtr(localPlayerGameScene) {
		return entities
	}
	err = read(procHandle, localPlayerGameScene+offsets.M_nodeToWorld, &localPlayerSceneOrigin)
	if err != nil {
		return entities
	}
	err = read(procHandle, clientDll+offsets.DwViewMatrix, &viewMatrix)
	if err != nil {
		return entities
	}
	for i := 0; i < 64; i++ {
		var tempEntity Entity
		var entityBones map[string]Vector2 = make(map[string]Vector2)
		var sanitizedName strings.Builder

		err = read(procHandle, entityList+uintptr((8*(i&0x7FFF)>>9)+16), &listEntry)
		if err != nil || !isValidPtr(listEntry) {
			continue
		}

		err = read(procHandle, listEntry+uintptr(112)*uintptr(i&0x1FF), &entityController)
		if err != nil || !isValidPtr(entityController) {
			continue
		}

		err = read(procHandle, entityController+offsets.M_hPlayerPawn, &entityControllerPawn)
		if err != nil || entityControllerPawn == 0 {
			continue
		}

		err = read(procHandle, entityList+uintptr(0x8*((entityControllerPawn&0x7FFF)>>9)+16), &listEntry)
		if err != nil || !isValidPtr(listEntry) {
			continue
		}

		err = read(procHandle, listEntry+uintptr(112)*uintptr(entityControllerPawn&0x1FF), &entityPawn)
		if err != nil || !isValidPtr(entityPawn) {
			continue
		}

		if entityPawn == localPlayerP {
			continue
		}

		err = read(procHandle, entityPawn+offsets.M_lifeState, &entityLifeState)
		if err != nil || entityLifeState != 256 {
			continue
		}

		err = read(procHandle, entityPawn+offsets.M_iTeamNum, &entityTeam)
		if err != nil || entityTeam == 0 {
			continue
		}
		if teamCheck {
			err = read(procHandle, localPlayerP+offsets.M_iTeamNum, &localTeam)
			if err != nil {
				continue
			}
			if localTeam == entityTeam {
				continue
			}
		}

		err = read(procHandle, entityPawn+offsets.M_iHealth, &entityHealth)
		if err != nil || entityHealth < 1 || entityHealth > 100 {
			continue
		}

		err = read(procHandle, entityPawn+offsets.M_ArmorValue, &entityArmor)
		if err != nil || entityArmor < 0 || entityArmor > 200 {
			entityArmor = 0
		}

		err = read(procHandle, entityController+offsets.M_sSanitizedPlayerName, &entityNameAddress)
		if err != nil || !isValidPtr(entityNameAddress) {
			continue
		}

		err = read(procHandle, entityNameAddress, &entityName)
		if err != nil || entityName == "" {
			continue
		}

		sanitizedName.Reset()
		for _, c := range entityName {
			if unicode.IsLetter(c) || unicode.IsDigit(c) || unicode.IsPunct(c) || unicode.IsSpace(c) {
				sanitizedName.WriteRune(c)
			}
		}
		sanitizedNameStr = strings.TrimSpace(sanitizedName.String())
		if sanitizedNameStr == "" {
			continue
		}

		err = read(procHandle, entityPawn+offsets.M_pGameSceneNode, &gameScene)
		if err != nil || !isValidPtr(gameScene) {
			continue
		}

		err = read(procHandle, gameScene+offsets.M_modelState+offsets.M_boneArray, &entityBoneArray)
		if err != nil || !isValidPtr(entityBoneArray) {
			continue
		}

		err = read(procHandle, entityPawn+offsets.M_vOldOrigin, &entityOrigin)
		if err != nil {
			continue
		}

		boneReadFailed := false
		if skeletonRendering || headCircle {
			for boneName, boneIndex := range bones {
				if !skeletonRendering && boneName != "head" {
					continue
				}

				err = read(procHandle, entityBoneArray+uintptr(boneIndex)*32, &currentBone)
				if err != nil {
					boneReadFailed = true
					break
				}
				if boneName == "head" {
					entityHead = currentBone
					if !skeletonRendering {
						break
					}
				}
				boneX, boneY := worldToScreen(viewMatrix, currentBone)
				if !isFinite32(boneX) || !isFinite32(boneY) {
					boneReadFailed = true
					break
				}
				entityBones[boneName] = Vector2{boneX, boneY}
			}
		}
		if boneReadFailed {
			continue
		}

		entityHeadTop = Vector3{entityHead.X, entityHead.Y, entityHead.Z + 7}
		entityHeadBottom = Vector3{entityHead.X, entityHead.Y, entityHead.Z - 5}
		screenPosHeadX, screenPosHeadTopY := worldToScreen(viewMatrix, entityHeadTop)
		_, screenPosHeadBottomY := worldToScreen(viewMatrix, entityHeadBottom)
		screenPosFeetX, screenPosFeetY := worldToScreen(viewMatrix, entityOrigin)
		entityBoxTop := Vector3{entityOrigin.X, entityOrigin.Y, entityOrigin.Z + 70}
		_, screenPosBoxTop := worldToScreen(viewMatrix, entityBoxTop)

		if !isFinite32(screenPosHeadX) || !isFinite32(screenPosHeadTopY) || !isFinite32(screenPosHeadBottomY) || !isFinite32(screenPosFeetX) || !isFinite32(screenPosFeetY) || !isFinite32(screenPosBoxTop) {
			continue
		}

		isOffscreen := screenPosHeadX <= 0 || screenPosFeetY <= 0 || screenPosHeadX >= float32(screenWidth) || screenPosHeadTopY >= float32(screenHeight)
		offX, offY := worldToScreenOffscreen(viewMatrix, entityOrigin)
		if !isFinite32(offX) || !isFinite32(offY) {
			continue
		}

		if !isOffscreen {
			boxHeight := screenPosFeetY - screenPosBoxTop
			if boxHeight <= 1 {
				continue
			}
			tempEntity.Rect = Rectangle{screenPosBoxTop, screenPosFeetX - boxHeight/4, screenPosFeetX + boxHeight/4, screenPosFeetY}
		}

		tempEntity.Health = entityHealth
		tempEntity.Armor = entityArmor
		tempEntity.Team = entityTeam
		tempEntity.Name = sanitizedNameStr
		tempEntity.Distance = entityOrigin.Dist(localPlayerSceneOrigin) / 39.3700787
		tempEntity.Position = Vector2{screenPosFeetX, screenPosFeetY}
		tempEntity.Bones = entityBones
		tempEntity.HeadPos = Vector3{screenPosHeadX, screenPosHeadTopY, screenPosHeadBottomY}
		tempEntity.Offscreen = isOffscreen
		tempEntity.OffscreenPos = Vector2{offX, offY}

		entities = append(entities, tempEntity)
	}
	return entities
}

func drawBombTimer(hdc win.HDC, procHandle windows.Handle, clientDll uintptr, screenWidth, screenHeight uintptr, offsets Offset) {
	if !bombTimerRendering {
		return
	}

	var plantedC4 uintptr
	err := read(procHandle, clientDll+offsets.DwPlantedC4, &plantedC4)
	if err != nil || !isValidPtr(plantedC4) {
		lastPlantedC4 = 0
		return
	}

	var c4Blow float32
	err = read(procHandle, plantedC4+offsets.M_flC4Blow, &c4Blow)
	if err != nil || c4Blow <= 0 {
		return
	}

	if plantedC4 != lastPlantedC4 {
		lastPlantedC4 = plantedC4
		bombPlantTime = time.Now()
	}

	elapsed := time.Since(bombPlantTime).Seconds()
	timeLeft := 40.0 - float32(elapsed)
	if timeLeft < 0 {
		timeLeft = 0
	}
	if timeLeft > 40.0 {
		timeLeft = 40.0
	}

	ratio := float64(timeLeft) / 40.0

	var rCol, gCol byte
	if ratio > 0.5 {
		rCol = byte(255 * (1.0 - ratio) * 2)
		gCol = 255
	} else {
		rCol = 255
		gCol = byte(255 * (ratio * 2))
	}

	gradientPen, _, _ := createPen.Call(win.PS_SOLID, 2, uintptr(rCol)|(uintptr(gCol)<<8))
	if gradientPen != 0 {
		defer deleteObject.Call(gradientPen)
	}

	var gameScene uintptr
	var bombOrigin Vector3
	err = read(procHandle, plantedC4+offsets.M_pGameSceneNode, &gameScene)
	if err == nil && isValidPtr(gameScene) {
		_ = read(procHandle, gameScene+offsets.M_nodeToWorld, &bombOrigin)
	}

	var viewMatrix Matrix
	if err := read(procHandle, clientDll+offsets.DwViewMatrix, &viewMatrix); err != nil {
		return
	}
	bx, by := worldToScreen(viewMatrix, bombOrigin)

	setBkMode.Call(uintptr(hdc), 1)

	if bx > 0 && by > 0 && bx < float32(screenWidth) && by < float32(screenHeight) {
		win.SelectObject(hdc, win.HGDIOBJ(gradientPen))
		win.Ellipse(hdc, int32(bx)-15, int32(by)-15, int32(bx)+15, int32(by)+15)

		timerStr := fmt.Sprintf("%.1fS", timeLeft)
		win.SetTextColor(hdc, win.RGB(rCol, gCol, 0))
		setTextAlign.Call(uintptr(hdc), 0x00000006)
		drawUTF16Text(hdc, int32(bx), int32(by)-28, timerStr)
	}
}

func drawSkeleton(hdc win.HDC, pen uintptr, bones map[string]Vector2) {
	win.SelectObject(hdc, win.HGDIOBJ(pen))
	win.MoveToEx(hdc, int(bones["head"].X), int(bones["head"].Y), nil)
	win.LineTo(hdc, int32(bones["neck_0"].X), int32(bones["neck_0"].Y))
	win.LineTo(hdc, int32(bones["spine_1"].X), int32(bones["spine_1"].Y))
	win.LineTo(hdc, int32(bones["spine_2"].X), int32(bones["spine_2"].Y))
	win.LineTo(hdc, int32(bones["pelvis"].X), int32(bones["pelvis"].Y))
	win.LineTo(hdc, int32(bones["leg_upper_L"].X), int32(bones["leg_upper_L"].Y))
	win.LineTo(hdc, int32(bones["leg_lower_L"].X), int32(bones["leg_lower_L"].Y))
	win.LineTo(hdc, int32(bones["ankle_L"].X), int32(bones["ankle_L"].Y))
	win.MoveToEx(hdc, int(bones["pelvis"].X), int(bones["pelvis"].Y), nil)
	win.LineTo(hdc, int32(bones["leg_upper_R"].X), int32(bones["leg_upper_R"].Y))
	win.LineTo(hdc, int32(bones["leg_lower_R"].X), int32(bones["leg_lower_R"].Y))
	win.LineTo(hdc, int32(bones["ankle_R"].X), int32(bones["ankle_R"].Y))
	win.MoveToEx(hdc, int(bones["spine_1"].X), int(bones["spine_1"].Y), nil)
	win.LineTo(hdc, int32(bones["arm_upper_L"].X), int32(bones["arm_upper_L"].Y))
	win.LineTo(hdc, int32(bones["arm_lower_L"].X), int32(bones["arm_lower_L"].Y))
	win.LineTo(hdc, int32(bones["hand_L"].X), int32(bones["hand_L"].Y))
	win.MoveToEx(hdc, int(bones["spine_1"].X), int(bones["spine_1"].Y), nil)
	win.LineTo(hdc, int32(bones["arm_upper_R"].X), int32(bones["arm_upper_R"].Y))
	win.LineTo(hdc, int32(bones["arm_lower_R"].X), int32(bones["arm_lower_R"].Y))
	win.LineTo(hdc, int32(bones["hand_R"].X), int32(bones["hand_R"].Y))
}

func drawHitmarker(hdc win.HDC, pen uintptr, screenWidth, screenHeight uintptr) {
	centerX := int(screenWidth / 2)
	centerY := int(screenHeight / 2)
	size := 8
	gap := 4

	win.SelectObject(hdc, win.HGDIOBJ(pen))
	win.MoveToEx(hdc, centerX-size, centerY-size, nil)
	win.LineTo(hdc, int32(centerX-gap), int32(centerY-gap))
	win.MoveToEx(hdc, centerX+gap, centerY+gap, nil)
	win.LineTo(hdc, int32(centerX+size), int32(centerY+size))
	win.MoveToEx(hdc, centerX+size, centerY-size, nil)
	win.LineTo(hdc, int32(centerX+gap), int32(centerY-gap))
	win.MoveToEx(hdc, centerX-gap, centerY+gap, nil)
	win.LineTo(hdc, int32(centerX-size), int32(centerY+size))
}

func initPenPools() {
	if penPoolsLoaded {
		return
	}
	for hp := 0; hp <= 100; hp++ {
		r := byte((100 - hp) * 255 / 100)
		g := byte(hp * 255 / 100)
		color := uintptr(r) | (uintptr(g) << 8)
		pen, _, _ := createPen.Call(win.PS_SOLID, 2, color)
		healthPens[hp] = pen
	}
	for deg := 0; deg < 360; deg++ {
		r, g, b := hsvToRGB(float64(deg), 1.0, 1.0)
		colorRef := uintptr(r) | (uintptr(g) << 8) | (uintptr(b) << 16)
		pen, _, _ := createPen.Call(win.PS_SOLID, 2, colorRef)
		rgbPens[deg] = pen
	}
	penPoolsLoaded = true
}

func getHealthPen(hp int32) uintptr {
	if hp < 0 {
		hp = 0
	} else if hp > 100 {
		hp = 100
	}
	return healthPens[hp]
}

func cleanupPenPools() {
	if !penPoolsLoaded {
		return
	}
	for i := 0; i <= 100; i++ {
		if healthPens[i] != 0 {
			deleteObject.Call(healthPens[i])
			healthPens[i] = 0
		}
	}
	for i := 0; i < 360; i++ {
		if rgbPens[i] != 0 {
			deleteObject.Call(rgbPens[i])
			rgbPens[i] = 0
		}
	}
	penPoolsLoaded = false
}

func renderEntityInfo(hdc win.HDC, tPen uintptr, gPen uintptr, oPen uintptr, hPen uintptr, aPen uintptr, rect Rectangle, hp int32, armor int32, name string, headPos Vector3, distance float32) {
	setBkMode.Call(uintptr(hdc), 1)

	if boxRendering {
		win.SelectObject(hdc, win.HGDIOBJ(tPen))
		win.MoveToEx(hdc, int(rect.Left), int(rect.Top), nil)
		win.LineTo(hdc, int32(rect.Right), int32(rect.Top))
		win.LineTo(hdc, int32(rect.Right), int32(rect.Bottom))
		win.LineTo(hdc, int32(rect.Left), int32(rect.Bottom))
		win.LineTo(hdc, int32(rect.Left), int32(rect.Top))

		win.SelectObject(hdc, win.HGDIOBJ(oPen))
		win.MoveToEx(hdc, int(rect.Left)-1, int(rect.Top)-1, nil)
		win.LineTo(hdc, int32(rect.Right)-1, int32(rect.Top)+1)
		win.LineTo(hdc, int32(rect.Right)+1, int32(rect.Bottom)+1)
		win.LineTo(hdc, int32(rect.Left)+1, int32(rect.Bottom)-1)
		win.LineTo(hdc, int32(rect.Left)-1, int32(rect.Top)-1)
	}

	if headCircle {
		radius := int32((int32(headPos.Z) - int32(headPos.Y)) / 2)
		win.SelectObject(hdc, win.HGDIOBJ(oPen))
		win.Ellipse(hdc, int32(headPos.X)-radius-1, int32(headPos.Y)-1, int32(headPos.X)+radius+1, int32(headPos.Z)+1)
		win.SelectObject(hdc, win.HGDIOBJ(hPen))
		win.Ellipse(hdc, int32(headPos.X)-radius, int32(headPos.Y), int32(headPos.X)+radius, int32(headPos.Z))
	}

	if healthBarRendering {
		dynamicHpPen := getHealthPen(hp)
		if dynamicHpPen != 0 {
			win.SelectObject(hdc, win.HGDIOBJ(dynamicHpPen))
			win.MoveToEx(hdc, int(rect.Left)-4, int(rect.Bottom)+1-int(float64(int(rect.Bottom)+1-int(rect.Top))*float64(hp)/100.0), nil)
			win.LineTo(hdc, int32(rect.Left)-4, int32(rect.Bottom)+1)
		}

		win.SelectObject(hdc, win.HGDIOBJ(oPen))
		win.MoveToEx(hdc, int(rect.Left)-5, int(rect.Top)-1, nil)
		win.LineTo(hdc, int32(rect.Left)-5, int32(rect.Bottom)+1)
		win.LineTo(hdc, int32(rect.Left)-3, int32(rect.Bottom)+1)
		win.LineTo(hdc, int32(rect.Left)-3, int32(rect.Top)-1)
		win.LineTo(hdc, int32(rect.Left)-5, int32(rect.Top)-1)
	}

	if armorBarRendering && armor > 0 {
		if armor > 100 {
			armor = 100
		}
		yPos := int(rect.Bottom) + 1 - int(float64(int(rect.Bottom)+1-int(rect.Top))*float64(armor)/100.0)
		win.SelectObject(hdc, win.HGDIOBJ(aPen))
		win.MoveToEx(hdc, int(rect.Right)+4, yPos, nil)
		win.LineTo(hdc, int32(rect.Right)+4, int32(rect.Bottom)+1)

		armorStr := fmt.Sprintf("%d", armor)
		win.SetTextColor(hdc, win.RGB(byte(0), byte(204), byte(255)))
		setTextAlign.Call(uintptr(hdc), 0x00000000)
		drawUTF16Text(hdc, int32(rect.Right)+8, int32(yPos)-4, armorStr)
	}

	if healthTextRendering {
		hpStr := fmt.Sprintf("%d", hp)
		win.SetTextColor(hdc, win.RGB(byte(0), byte(255), byte(50)))
		setTextAlign.Call(uintptr(hdc), 0x00000002)
		if healthBarRendering {
			drawUTF16Text(hdc, int32(rect.Left)-8, int32(int(rect.Bottom)+1-int(float64(int(rect.Bottom)+1-int(rect.Top))*float64(hp)/100.0)), hpStr)
		} else {
			drawUTF16Text(hdc, int32(rect.Left)-4, int32(rect.Top), hpStr)
		}
	}

	if nameRendering {
		win.SetTextColor(hdc, win.RGB(byte(255), byte(255), byte(255)))
		setTextAlign.Call(uintptr(hdc), 0x00000006)
		drawUTF16Text(hdc, int32(rect.Left)+int32((int32(rect.Right)-int32(rect.Left))/2), int32(rect.Top)-14, name)
	}

	if distanceRendering {
		distStr := fmt.Sprintf("%.0fm", distance)
		win.SetTextColor(hdc, win.RGB(byte(255), byte(255), byte(150)))
		setTextAlign.Call(uintptr(hdc), 0x00000006)
		drawUTF16Text(hdc, int32(rect.Left)+int32((int32(rect.Right)-int32(rect.Left))/2), int32(rect.Bottom)+2, distStr)
	}
}

func drawSnakeRGBBorder(hdc win.HDC, left, top, right, bottom int32) {
	w := float64(right - left)
	h := float64(bottom - top)
	if w <= 4 || h <= 4 {
		return
	}

	perimeter := 2 * (w + h)
	step := 6.0
	trailHueSpan := 140.0

	pointAt := func(d float64) (int32, int32) {
		d = math.Mod(d, perimeter)
		if d < 0 {
			d += perimeter
		}
		switch {
		case d < h:
			return left, top + int32(d)
		case d < h+w:
			return left + int32(d-h), bottom
		case d < 2*h+w:
			return right, bottom - int32(d-(h+w))
		default:
			return right - int32(d-(2*h+w)), top
		}
	}

	headOffset := math.Mod(currentHue*(perimeter/360.0), perimeter)

	for d := 0.0; d < perimeter; d += step {
		nextD := d + step
		if nextD > perimeter {
			nextD = perimeter
		}

		x1, y1 := pointAt(d)
		x2, y2 := pointAt(nextD)

		rel := math.Mod(headOffset-d+perimeter, perimeter)
		hue := math.Mod(360.0-(rel/perimeter)*trailHueSpan+currentHue, 360.0)
		hueIdx := int(hue) % 360
		if hueIdx < 0 {
			hueIdx += 360
		}

		pen := rgbPens[hueIdx]
		if pen != 0 {
			prevPen, _, _ := selectObject.Call(uintptr(hdc), pen)
			win.MoveToEx(hdc, int(x1), int(y1), nil)
			win.LineTo(hdc, x2, y2)
			selectObject.Call(uintptr(hdc), prevPen)
		}
	}
}

var cleanupOnce sync.Once

func cleanupResources(hwnd win.HWND, hdc win.HDC, memhdc win.HDC, memBitmap win.HBITMAP, oldBitmap uintptr, bgBrush uintptr, font uintptr, procHandle windows.Handle, extraPens ...uintptr) {
	cleanupOnce.Do(func() {
		if memhdc != 0 {
			if oldBitmap != 0 {
				selectObject.Call(uintptr(memhdc), oldBitmap)
			}
			deleteDC.Call(uintptr(memhdc))
		}
		if memBitmap != 0 {
			deleteObject.Call(uintptr(memBitmap))
		}
		if bgBrush != 0 {
			deleteObject.Call(bgBrush)
		}
		if font != 0 {
			deleteObject.Call(font)
		}
		for _, pen := range extraPens {
			if pen != 0 {
				deleteObject.Call(pen)
			}
		}
		if hdc != 0 && hwnd != 0 {
			win.ReleaseDC(hwnd, hdc)
		}
		if procHandle != 0 && procHandle != windows.InvalidHandle {
			windows.CloseHandle(procHandle)
		}
		cleanupPenPools()
	})
}

func getMenuHeight(itemCount int, headerCount int) int32 {
	topY := int32(30)
	headerBoxHeight := int32(38)
	topPadding := int32(7)
	normalItems := int32(itemCount - headerCount)
	if normalItems < 0 {
		normalItems = 0
	}
	bodyHeight := int32(headerCount)*22 + normalItems*23
	footerSpace := int32(34)
	return topY + headerBoxHeight + topPadding + bodyHeight + footerSpace
}

func drawInGameMenu(hdc win.HDC) {
	if !menuOpen {
		return
	}

	setTextAlign.Call(uintptr(hdc), 0)
	setBkMode.Call(uintptr(hdc), 1)

	currentColor := getCurrentColorName()
	isEN := menuLang == "en"

	type menuItem struct {
		label    string
		status   string
		active   bool
		isHeader bool
		tag      string
	}

	var items []menuItem
	if isEN {
		items = []menuItem{
			{"--- ESP SETTINGS ---", "", false, true, ""},
			{"[F1] Box ESP", getStatusLabel(boxRendering), boxRendering, false, "toggle"},
			{"[F2] Skeleton ESP", getStatusLabel(skeletonRendering), skeletonRendering, false, "toggle"},
			{"[F3] Head Circle", getStatusLabel(headCircle), headCircle, false, "toggle"},
			{"[F4] Team Check", getStatusLabel(teamCheck), teamCheck, false, "toggle"},

			{"--- VISUAL & INFO ---", "", false, true, ""},
			{"[F5] Health Bar", getStatusLabel(healthBarRendering), healthBarRendering, false, "toggle"},
			{"[F9] Armor Bar", getStatusLabel(armorBarRendering), armorBarRendering, false, "toggle"},
			{"[F6] Player Name", getStatusLabel(nameRendering), nameRendering, false, "toggle"},
			{"[F7] Distance Display", getStatusLabel(distanceRendering), distanceRendering, false, "toggle"},
			{"[F10] Hitmarker", getStatusLabel(hitmarkerRendering), hitmarkerRendering, false, "toggle"},
			{"[END] Hit Sound", getStatusLabel(hitSoundRendering), hitSoundRendering, false, "toggle"},
			{"[F12] Bomb Timer", getStatusLabel(bombTimerRendering), bombTimerRendering, false, "toggle"},
			{"[CTRL + P] Spectator List", getStatusLabel(spectatorListRendering), spectatorListRendering, false, "toggle"},
			{"[DOWN] Offscreen Arrow", getStatusLabel(arrowRendering), arrowRendering, false, "toggle"},
			{"[F8] ESP Theme Color", "[" + currentColor + "]", true, false, "color"},

			{"--- SYSTEM & CONTROLS ---", "", false, true, ""},
			{"[HOME] Menu Language", "[ EN ]", true, false, "lang"},
			{"[ENTER] Theme", getThemeLabel(isEN), newYearTheme, false, "theme"},
			{"[PGDN] Anti-OBS", getStatusLabel(antiOBS), antiOBS, false, "toggle"},
			{"[PGUP] Reset Default", "[ RESET ]", true, false, "reset"},
			{"[F11] Save Config", "[ SAVE ]", true, false, "save"},
			{"[DELETE] Panic Button", "[ EXIT ]", true, false, "panic"},
		}
	} else {
		items = []menuItem{
			{"--- ESP AYARLARI ---", "", false, true, ""},
			{"[F1] Box ESP", getStatusLabel(boxRendering), boxRendering, false, "toggle"},
			{"[F2] Skeleton ESP", getStatusLabel(skeletonRendering), skeletonRendering, false, "toggle"},
			{"[F3] Head Circle", getStatusLabel(headCircle), headCircle, false, "toggle"},
			{"[F4] Team Check", getStatusLabel(teamCheck), teamCheck, false, "toggle"},

			{"--- GÖRSEL & BİLGİ ---", "", false, true, ""},
			{"[F5] Health Bar", getStatusLabel(healthBarRendering), healthBarRendering, false, "toggle"},
			{"[F9] Armor Bar", getStatusLabel(armorBarRendering), armorBarRendering, false, "toggle"},
			{"[F6] Player Name", getStatusLabel(nameRendering), nameRendering, false, "toggle"},
			{"[F7] Distance Display", getStatusLabel(distanceRendering), distanceRendering, false, "toggle"},
			{"[F10] Hitmarker", getStatusLabel(hitmarkerRendering), hitmarkerRendering, false, "toggle"},
			{"[END] Hit Sound", getStatusLabel(hitSoundRendering), hitSoundRendering, false, "toggle"},
			{"[F12] Bomb Timer", getStatusLabel(bombTimerRendering), bombTimerRendering, false, "toggle"},
			{"[CTRL + P] İzleyici Listesi", getStatusLabel(spectatorListRendering), spectatorListRendering, false, "toggle"},
			{"[DOWN] Ekran Dışı Ok", getStatusLabel(arrowRendering), arrowRendering, false, "toggle"},
			{"[F8] ESP Tema Rengi", "[" + currentColor + "]", true, false, "color"},

			{"--- SİSTEM & KONTROL ---", "", false, true, ""},
			{"[HOME] Menü Dili", "[ TR ]", true, false, "lang"},
			{"[ENTER] Tema", getThemeLabel(isEN), newYearTheme, false, "theme"},
			{"[PGDN] Anti-OBS", getStatusLabel(antiOBS), antiOBS, false, "toggle"},
			{"[PGUP] Varsayılana Dön", "[ SIFIRLA ]", true, false, "reset"},
			{"[F11] Config Kaydet", "[ KAYDET ]", true, false, "save"},
			{"[DELETE] Panic Button", "[ ÇIKIŞ ]", true, false, "panic"},
		}
	}

	headerCount := 0
	for _, it := range items {
		if it.isHeader {
			headerCount++
		}
	}

	menuLeft := int32(30)
	menuTop := int32(30)
	menuRight := int32(380)
	menuBottom := getMenuHeight(len(items), headerCount)

	menuBgColor := uintptr(0x0b0d12)
	headerBgColor := uintptr(0x16120f)
	sepColor := uintptr(win.RGB(40, 48, 64))
	subAccentColor := uintptr(win.RGB(0, 200, 255))

	if newYearTheme {
		menuBgColor = uintptr(win.RGB(14, 22, 18))
		headerBgColor = uintptr(win.RGB(38, 16, 20))
		sepColor = uintptr(win.RGB(65, 175, 105))
		subAccentColor = uintptr(win.RGB(255, 75, 85))
	}

	menuBrush, _, _ := createSolidBrush.Call(menuBgColor)
	nullPen, _, _ := createPen.Call(win.PS_NULL, 0, 0)

	oldBrush, _, _ := selectObject.Call(uintptr(hdc), menuBrush)
	oldPen, _, _ := selectObject.Call(uintptr(hdc), nullPen)

	rectangleProc.Call(uintptr(hdc), uintptr(menuLeft), uintptr(menuTop), uintptr(menuRight), uintptr(menuBottom))

	selectObject.Call(uintptr(hdc), oldPen)
	selectObject.Call(uintptr(hdc), oldBrush)
	deleteObject.Call(nullPen)
	deleteObject.Call(menuBrush)

	headerHeight := int32(38)
	headerBottom := menuTop + headerHeight

	headerBrush, _, _ := createSolidBrush.Call(headerBgColor)
	headerRect := win.RECT{Left: menuLeft + 1, Top: menuTop + 1, Right: menuRight - 1, Bottom: headerBottom}
	fillRectProc.Call(uintptr(hdc), uintptr(unsafe.Pointer(&headerRect)), headerBrush)
	deleteObject.Call(headerBrush)

	sepPen, _, _ := createPen.Call(win.PS_SOLID, 1, sepColor)
	if sepPen != 0 {
		prevPen, _, _ := selectObject.Call(uintptr(hdc), sepPen)
		win.MoveToEx(hdc, int(menuLeft+1), int(headerBottom), nil)
		win.LineTo(hdc, int32(menuRight-1), int32(headerBottom))
		selectObject.Call(uintptr(hdc), prevPen)
		deleteObject.Call(sepPen)
	}

	brandMain := "MESNEVI"
	brandMainUTF16, _ := windows.UTF16FromString(brandMain)
	mainLen := len(brandMainUTF16) - 1
	titleX := menuLeft + 16
	titleY := menuTop + 13

	var textSize struct {
		cx int32
		cy int32
	}
	if mainLen > 0 {
		getTextExtentPoint32.Call(
			uintptr(hdc),
			uintptr(unsafe.Pointer(&brandMainUTF16[0])),
			uintptr(mainLen),
			uintptr(unsafe.Pointer(&textSize)),
		)
	}

	setTextColor.Call(uintptr(hdc), uintptr(win.RGB(245, 248, 255)))
	drawUTF16Text(hdc, titleX, titleY, brandMain)

	setTextColor.Call(uintptr(hdc), subAccentColor)
	brandSub := "_EXTERNAL"
	if newYearTheme {
		brandSub = "_EXTERNAL '27"
	}
	subX := titleX + textSize.cx
	drawUTF16Text(hdc, subX, titleY, brandSub)

	verText := "v" + currentVersion
	if strings.HasPrefix(currentVersion, "v") {
		verText = currentVersion
	}
	setTextColor.Call(uintptr(hdc), uintptr(win.RGB(130, 145, 170)))
	setTextAlign.Call(uintptr(hdc), 0x00000002)
	drawUTF16Text(hdc, menuRight-12, menuTop+13, verText)
	setTextAlign.Call(uintptr(hdc), 0)

	startY := headerBottom + 7
	headerX := menuLeft + 15
	labelX := menuLeft + 25
	statusX := menuLeft + 230
	swatchLeft := menuRight - 38
	swatchRight := menuRight - 12

	for _, item := range items {
		if item.isHeader {
			headerColor := uintptr(win.RGB(140, 150, 170))
			if newYearTheme {
				headerColor = uintptr(win.RGB(115, 215, 145))
			}
			setTextColor.Call(uintptr(hdc), headerColor)
			drawUTF16Text(hdc, headerX, startY, item.label)
			startY += 22
			continue
		}

		labelColor := uintptr(win.RGB(145, 155, 175))
		if item.active {
			labelColor = uintptr(win.RGB(230, 235, 245))
		}
		setTextColor.Call(uintptr(hdc), labelColor)
		drawUTF16Text(hdc, labelX, startY, item.label)

		var previewColor uintptr
		switch skeletonColorIndex {
		case 0:
			previewColor = uintptr(win.RGB(120, 142, 255))
		case 1:
			previewColor = uintptr(win.RGB(120, 255, 125))
		case 2:
			previewColor = uintptr(win.RGB(255, 120, 122))
		case 3:
			previewColor = uintptr(win.RGB(255, 215, 0))
		case 4:
			previewColor = uintptr(win.RGB(128, 0, 128))
		case 5:
			previewColor = uintptr(win.RGB(0, 255, 255))
		default:
			previewColor = uintptr(win.RGB(255, 255, 255))
		}

		switch item.tag {
		case "save", "lang":
			setTextColor.Call(uintptr(hdc), uintptr(win.RGB(0, 200, 255)))
		case "theme":
			if newYearTheme {
				setTextColor.Call(uintptr(hdc), uintptr(win.RGB(255, 210, 75)))
			} else {
				setTextColor.Call(uintptr(hdc), uintptr(win.RGB(150, 160, 180)))
			}
		case "reset":
			setTextColor.Call(uintptr(hdc), uintptr(win.RGB(255, 190, 0)))
		case "panic":
			setTextColor.Call(uintptr(hdc), uintptr(win.RGB(255, 70, 70)))
		case "color":
			setTextColor.Call(uintptr(hdc), previewColor)
		default:
			if item.active {
				setTextColor.Call(uintptr(hdc), uintptr(win.RGB(0, 255, 120)))
			} else {
				setTextColor.Call(uintptr(hdc), uintptr(win.RGB(240, 60, 60)))
			}
		}

		drawUTF16Text(hdc, statusX, startY, item.status)

		if item.tag == "color" {
			swatchBrush, _, _ := createSolidBrush.Call(previewColor)
			if swatchBrush != 0 {
				swatchRect := win.RECT{Left: swatchLeft, Top: startY + 2, Right: swatchRight, Bottom: startY + 16}
				fillRectProc.Call(uintptr(hdc), uintptr(unsafe.Pointer(&swatchRect)), swatchBrush)
				deleteObject.Call(swatchBrush)
			}
		}

		startY += 23
	}

	setTextColor.Call(uintptr(hdc), uintptr(win.RGB(110, 120, 140)))
	footer := "[INSERT] Menuyu Gizle / Goster"
	if isEN {
		footer = "[INSERT] Hide / Show Menu"
	}
	drawUTF16Text(hdc, 50, startY+5, footer)

	drawSnakeRGBBorder(hdc, menuLeft, menuTop, menuRight, menuBottom)
}

func getSpectators(procHandle windows.Handle, clientDll uintptr, offsets Offset) []string {
	var spectators []string
	if !spectatorListRendering || offsets.M_pObserverServices == 0 || offsets.M_hObserverTarget == 0 {
		return spectators
	}

	var entityList uintptr
	if err := read(procHandle, clientDll+offsets.DwEntityList, &entityList); err != nil || !isValidPtr(entityList) {
		return spectators
	}

	var localPlayerP uintptr
	if err := read(procHandle, clientDll+offsets.DwLocalPlayerPawn, &localPlayerP); err != nil || !isValidPtr(localPlayerP) {
		return spectators
	}

	var localController uintptr
	for i := 1; i <= 64; i++ {
		var listEntry uintptr
		if err := read(procHandle, entityList+uintptr((8*(i&0x7FFF)>>9)+16), &listEntry); err != nil || !isValidPtr(listEntry) {
			continue
		}

		var ctrl uintptr
		if err := read(procHandle, listEntry+uintptr(112)*uintptr(i&0x1FF), &ctrl); err != nil || !isValidPtr(ctrl) {
			continue
		}

		var pawnHandle uint32
		if err := read(procHandle, ctrl+offsets.M_hPlayerPawn, &pawnHandle); err != nil || pawnHandle == 0 {
			continue
		}

		var pawnEntry uintptr
		if err := read(procHandle, entityList+uintptr(0x8*((pawnHandle&0x7FFF)>>9)+16), &pawnEntry); err != nil || !isValidPtr(pawnEntry) {
			continue
		}

		var pawn uintptr
		if err := read(procHandle, pawnEntry+uintptr(112)*uintptr(pawnHandle&0x1FF), &pawn); err != nil || !isValidPtr(pawn) {
			continue
		}

		if pawn == localPlayerP {
			localController = ctrl
			break
		}
	}

	pawnOffset := offsets.M_hPawn
	if pawnOffset == 0 {
		pawnOffset = offsets.M_hPlayerPawn
	}

	for i := 1; i <= 64; i++ {
		var listEntry uintptr
		if err := read(procHandle, entityList+uintptr((8*(i&0x7FFF)>>9)+16), &listEntry); err != nil || !isValidPtr(listEntry) {
			continue
		}

		var ctrl uintptr
		if err := read(procHandle, listEntry+uintptr(112)*uintptr(i&0x1FF), &ctrl); err != nil || !isValidPtr(ctrl) {
			continue
		}

		if ctrl == localController {
			continue
		}

		var pawnHandle uint32
		if err := read(procHandle, ctrl+pawnOffset, &pawnHandle); err != nil || pawnHandle == 0 || pawnHandle == 0xFFFFFFFF {
			continue
		}

		var pawnEntry uintptr
		if err := read(procHandle, entityList+uintptr(0x8*((pawnHandle&0x7FFF)>>9)+16), &pawnEntry); err != nil || !isValidPtr(pawnEntry) {
			continue
		}

		var pawn uintptr
		if err := read(procHandle, pawnEntry+uintptr(112)*uintptr(pawnHandle&0x1FF), &pawn); err != nil || !isValidPtr(pawn) {
			continue
		}

		var obsServices uintptr
		if err := read(procHandle, pawn+offsets.M_pObserverServices, &obsServices); err != nil || !isValidPtr(obsServices) {
			continue
		}

		var targetHandle uint32
		if err := read(procHandle, obsServices+offsets.M_hObserverTarget, &targetHandle); err != nil || targetHandle == 0 || targetHandle == 0xFFFFFFFF {
			continue
		}

		var targetEntry uintptr
		if err := read(procHandle, entityList+uintptr(0x8*((targetHandle&0x7FFF)>>9)+16), &targetEntry); err != nil || !isValidPtr(targetEntry) {
			continue
		}

		var targetObj uintptr
		if err := read(procHandle, targetEntry+uintptr(112)*uintptr(targetHandle&0x1FF), &targetObj); err != nil || !isValidPtr(targetObj) {
			continue
		}

		if targetObj != localPlayerP && (localController == 0 || targetObj != localController) {
			continue
		}

		var nameAddr uintptr
		var rawName string
		if err := read(procHandle, ctrl+offsets.M_sSanitizedPlayerName, &nameAddr); err != nil || !isValidPtr(nameAddr) {
			continue
		}
		if err := read(procHandle, nameAddr, &rawName); err != nil || rawName == "" {
			continue
		}

		var b strings.Builder
		for _, c := range rawName {
			if unicode.IsLetter(c) || unicode.IsDigit(c) || unicode.IsPunct(c) || unicode.IsSpace(c) {
				b.WriteRune(c)
			}
		}
		cleanName := strings.TrimSpace(b.String())
		if cleanName != "" {
			spectators = append(spectators, cleanName)
		}
	}

	return spectators
}

func getFlashRemaining(procHandle windows.Handle, pawn uintptr, offsets Offset) float32 {
	if pawn == 0 || offsets.M_flFlashDuration == 0 {
		flashTrackActive = false
		lastFlashRaw = 0
		return 0
	}

	var flashDur float32
	if err := read(procHandle, pawn+offsets.M_flFlashDuration, &flashDur); err != nil {
		flashTrackActive = false
		lastFlashRaw = 0
		return 0
	}

	if flashDur <= 0.05 || flashDur > 15 {
		lastFlashRaw = 0
		if !flashTrackActive {
			return 0
		}
		elapsed := float32(time.Since(flashTrackStart).Seconds())
		remaining := flashTrackTotal - elapsed
		if remaining <= 0 {
			flashTrackActive = false
			return 0
		}
		return remaining
	}

	isNewFlash := math.Abs(float64(flashDur-lastFlashRaw)) > 0.15
	lastFlashRaw = flashDur

	if isNewFlash {
		if !flashTrackActive {
			flashTrackActive = true
			flashTrackStart = time.Now()
			flashTrackTotal = flashDur
			return flashDur
		}

		elapsed := float32(time.Since(flashTrackStart).Seconds())
		currentRem := flashTrackTotal - elapsed
		if flashDur > currentRem+0.35 {
			flashTrackStart = time.Now()
			flashTrackTotal = flashDur
			return flashDur
		}
	}

	if !flashTrackActive {
		return 0
	}

	elapsed := float32(time.Since(flashTrackStart).Seconds())
	remaining := flashTrackTotal - elapsed
	if remaining <= 0 {
		flashTrackActive = false
		return 0
	}

	return remaining
}

func drawFlashBar(hdc win.HDC, x, y, width int32, flashSec float32) {
	if flashSec <= 0 {
		return
	}
	maxSec := float32(3.5)
	ratio := flashSec / maxSec
	if ratio > 1.0 {
		ratio = 1.0
	}
	barH := int32(5)
	fillW := int32(float32(width) * ratio)

	bgBrush, _, _ := createSolidBrush.Call(uintptr(win.RGB(20, 24, 32)))
	bgRect := win.RECT{Left: x, Top: y, Right: x + width, Bottom: y + barH}
	fillRectProc.Call(uintptr(hdc), uintptr(unsafe.Pointer(&bgRect)), bgBrush)
	deleteObject.Call(bgBrush)

	if fillW > 0 {
		fgBrush, _, _ := createSolidBrush.Call(uintptr(win.RGB(0, 220, 255)))
		fgRect := win.RECT{Left: x, Top: y, Right: x + fillW, Bottom: y + barH}
		fillRectProc.Call(uintptr(hdc), uintptr(unsafe.Pointer(&fgRect)), fgBrush)
		deleteObject.Call(fgBrush)
	}
}

func drawOffscreenArrow(hdc win.HDC, screenW, screenH, targetX, targetY, distance float32, color win.COLORREF) {
	cx := screenW * 0.5
	cy := screenH * 0.5
	dx := targetX - cx
	dy := targetY - cy

	angle := math.Atan2(float64(dy), float64(dx))
	radius := float64(140)

	tipX := int32(cx + float32(math.Cos(angle)*radius))
	tipY := int32(cy + float32(math.Sin(angle)*radius))

	leftAngle := angle + 2.55
	rightAngle := angle - 2.55
	size := float64(12)

	leftX := int32(float64(tipX) + math.Cos(leftAngle)*size)
	leftY := int32(float64(tipY) + math.Sin(leftAngle)*size)
	rightX := int32(float64(tipX) + math.Cos(rightAngle)*size)
	rightY := int32(float64(tipY) + math.Sin(rightAngle)*size)

	pen, _, _ := createPen.Call(win.PS_SOLID, 2, uintptr(color))
	oldPen, _, _ := selectObject.Call(uintptr(hdc), pen)

	gdi32.NewProc("MoveToEx").Call(uintptr(hdc), uintptr(tipX), uintptr(tipY), 0)
	gdi32.NewProc("LineTo").Call(uintptr(hdc), uintptr(leftX), uintptr(leftY))
	gdi32.NewProc("MoveToEx").Call(uintptr(hdc), uintptr(tipX), uintptr(tipY), 0)
	gdi32.NewProc("LineTo").Call(uintptr(hdc), uintptr(rightX), uintptr(rightY))

	selectObject.Call(uintptr(hdc), oldPen)
	deleteObject.Call(pen)

	if distanceRendering && distance >= 0 {
		distText := fmt.Sprintf("%.0fm", distance)
		textX := int32(float64(tipX) - math.Cos(angle)*22)
		textY := int32(float64(tipY) - math.Sin(angle)*22 - 7)
		setTextColor.Call(uintptr(hdc), uintptr(color))
		drawUTF16Text(hdc, textX, textY, distText)
	}
}

func drawSpectatorList(hdc win.HDC, spectators []string) {
	if !spectatorListRendering {
		return
	}

	setTextAlign.Call(uintptr(hdc), 0)
	setBkMode.Call(uintptr(hdc), 1)

	isEN := menuLang == "en"
	title := "İZLEYİCİLER"
	emptyText := "Kimse izlemiyor"
	if isEN {
		title = "SPECTATORS"
		emptyText = "No spectators"
	}

	left := int32(30)
	if menuOpen {
		left = int32(392)
	}
	top := int32(30)
	width := int32(210)
	right := left + width

	rowCount := len(spectators)
	if rowCount == 0 {
		rowCount = 1
	}
	headerH := int32(30)
	bottom := top + headerH + int32(rowCount)*21 + 10

	panelBrush, _, _ := createSolidBrush.Call(uintptr(0x0b0d12))
	borderPen, _, _ := createPen.Call(win.PS_SOLID, 1, uintptr(win.RGB(40, 48, 64)))

	oldBrush, _, _ := selectObject.Call(uintptr(hdc), panelBrush)
	oldPen, _, _ := selectObject.Call(uintptr(hdc), borderPen)
	rectangleProc.Call(uintptr(hdc), uintptr(left), uintptr(top), uintptr(right), uintptr(bottom))
	selectObject.Call(uintptr(hdc), oldPen)
	selectObject.Call(uintptr(hdc), oldBrush)
	deleteObject.Call(borderPen)
	deleteObject.Call(panelBrush)

	headerBrush, _, _ := createSolidBrush.Call(uintptr(0x16120f))
	headerRect := win.RECT{Left: left + 1, Top: top + 1, Right: right - 1, Bottom: top + headerH}
	fillRectProc.Call(uintptr(hdc), uintptr(unsafe.Pointer(&headerRect)), headerBrush)
	deleteObject.Call(headerBrush)

	setTextColor.Call(uintptr(hdc), uintptr(win.RGB(0, 200, 255)))
	drawUTF16Text(hdc, left+12, top+8, title)

	y := top + headerH + 7
	if len(spectators) == 0 {
		setTextColor.Call(uintptr(hdc), uintptr(win.RGB(130, 140, 160)))
		drawUTF16Text(hdc, left+12, y, emptyText)
		return
	}

	setTextColor.Call(uintptr(hdc), uintptr(win.RGB(235, 240, 250)))
	for _, name := range spectators {
		drawUTF16Text(hdc, left+12, y, name)
		y += 21
	}
}

func windowProc(hwnd win.HWND, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case win.WM_TIMER:
		return 0
	case win.WM_DESTROY:
		win.PostQuitMessage(0)
		return 0
	default:
		return win.DefWindowProc(hwnd, msg, wParam, lParam)
	}
}

func applyAntiOBS() {
	if globalHWND == 0 {
		return
	}
	affinity := wdaNone
	if antiOBS {
		affinity = wdaExcludeFromCapture
	}
	setWindowDisplayAffinity.Call(uintptr(globalHWND), affinity)
	win.ShowWindow(globalHWND, win.SW_HIDE)
	win.ShowWindow(globalHWND, win.SW_SHOWNA)
}

func initWindow(screenWidth uintptr, screenHeight uintptr) win.HWND {
	randClassName := generateRandomString(12)
	randWindowTitle := generateRandomString(16)

	className, err := windows.UTF16PtrFromString(randClassName)
	if err != nil {
		logAndSleep("Error creating window class name", err)
		return 0
	}
	windowTitle, err := windows.UTF16PtrFromString(randWindowTitle)
	if err != nil {
		logAndSleep("Error creating window title", err)
		return 0
	}

	wc := win.WNDCLASSEX{
		CbSize:        uint32(unsafe.Sizeof(win.WNDCLASSEX{})),
		Style:         win.CS_HREDRAW | win.CS_VREDRAW,
		LpfnWndProc:   syscall.NewCallback(windowProc),
		CbWndExtra:    0,
		HInstance:     win.GetModuleHandle(nil),
		HIcon:         win.LoadIcon(0, (*uint16)(unsafe.Pointer(uintptr(win.IDI_APPLICATION)))),
		HCursor:       win.LoadCursor(0, (*uint16)(unsafe.Pointer(uintptr(win.IDC_ARROW)))),
		HbrBackground: win.COLOR_WINDOW,
		LpszMenuName:  nil,
		LpszClassName: className,
		HIconSm:       win.LoadIcon(0, (*uint16)(unsafe.Pointer(uintptr(win.IDI_APPLICATION)))),
	}

	if atom := win.RegisterClassEx(&wc); atom == 0 {
		logAndSleep("Error registering window class", fmt.Errorf("%v", win.GetLastError()))
		return 0
	}

	hInstance := win.GetModuleHandle(nil)
	hwnd := win.CreateWindowEx(
		win.WS_EX_TOPMOST|win.WS_EX_NOACTIVATE|win.WS_EX_LAYERED,
		className,
		windowTitle,
		win.WS_POPUP,
		0,
		0,
		int32(screenWidth),
		int32(screenHeight),
		0,
		0,
		hInstance,
		nil,
	)
	if hwnd == 0 {
		logAndSleep("Error creating window", fmt.Errorf("%v", win.GetLastError()))
		return 0
	}

	result, _, _ := setLayeredWindowAttributes.Call(uintptr(hwnd), 0x000000, 0, 0x00000001)
	if result == 0 {
		logAndSleep("Error setting layered window attributes", fmt.Errorf("%v", win.GetLastError()))
	}
	style := win.GetWindowLongPtr(hwnd, win.GWL_EXSTYLE)
	style |= win.WS_EX_TRANSPARENT
	win.SetWindowLongPtr(hwnd, win.GWL_EXSTYLE, style)

	const WDA_EXCLUDEFROMCAPTURE = 0x00000011
	setWindowDisplayAffinity.Call(uintptr(hwnd), uintptr(WDA_EXCLUDEFROMCAPTURE))

	showCursor.Call(0)
	win.ShowWindow(hwnd, win.SW_SHOWDEFAULT)
	return hwnd
}

func isKeyPressed(vKey int) bool {
	ret, _, _ := GetAsyncKeyState.Call(uintptr(vKey))
	return (ret & 0x8000) != 0
}

func isKeyDown(vKey int) bool {
	ret, _, _ := GetAsyncKeyState.Call(uintptr(vKey))
	return (ret & 0x8000) != 0
}

func listenHotkeys() {
	for {
		if isKeyPressed(0x2D) {
			menuOpen = !menuOpen
			playBeep(menuOpen)
		}
		if isKeyPressed(0x70) {
			boxRendering = !boxRendering
			playBeep(boxRendering)
		}
		if isKeyPressed(0x71) {
			skeletonRendering = !skeletonRendering
			playBeep(skeletonRendering)
		}
		if isKeyPressed(0x72) {
			headCircle = !headCircle
			playBeep(headCircle)
		}
		if isKeyPressed(0x73) {
			teamCheck = !teamCheck
			playBeep(teamCheck)
		}
		if isKeyPressed(0x74) {
			healthBarRendering = !healthBarRendering
			playBeep(healthBarRendering)
		}
		if isKeyPressed(0x75) {
			nameRendering = !nameRendering
			playBeep(nameRendering)
		}
		if isKeyPressed(0x76) {
			distanceRendering = !distanceRendering
			playBeep(distanceRendering)
		}
		if isKeyPressed(0x0D) {
			toggleNewYearTheme()
			playBeep(newYearTheme)
		}
		if isKeyPressed(0x77) {
			skeletonColorIndex = (skeletonColorIndex + 1) % len(themePens)
			skeletonColor = themePens[skeletonColorIndex]
			playBeep(true)
		}
		if isKeyPressed(0x78) {
			armorBarRendering = !armorBarRendering
			playBeep(armorBarRendering)
		}
		if isKeyPressed(0x79) {
			hitmarkerRendering = !hitmarkerRendering
			playBeep(hitmarkerRendering)
		}
		if isKeyPressed(0x23) {
			hitSoundRendering = !hitSoundRendering
			playBeep(hitSoundRendering)
		}
		if isKeyPressed(0x28) {
			arrowRendering = !arrowRendering
			playBeep(arrowRendering)
		}
		if isKeyPressed(0x7B) {
			bombTimerRendering = !bombTimerRendering
			playBeep(bombTimerRendering)
		}
		if isKeyDown(0x11) && isKeyPressed(0x50) {
	        spectatorListRendering = !spectatorListRendering
	        playBeep(spectatorListRendering)
        }
		if isKeyPressed(0x7A) {
			saveConfig()
			playBeep(true)
		}
		if isKeyPressed(0x2E) {
			playBeep(false)
			cleanupResources(0, globalHDC, memhdc, memBitmap, oldMemBitmap, bgBrush, globalFont, globalProcHandle, themePens...)
			os.Exit(0)
		}
		if isKeyPressed(0x24) {
			toggleMenuLang()
			playBeep(true)
		}
		if isKeyPressed(0x21) {
			resetToDefault(true)
			playBeep(true)
		}
		if isKeyPressed(0x22) {
			antiOBS = !antiOBS
			applyAntiOBS()
			playBeep(antiOBS)
		}

		time.Sleep(50 * time.Millisecond)
	}
}

type enumWindowCtx struct {
	pid  uint32
	hwnd win.HWND
}

var enumWindowsProc = user32.NewProc("EnumWindows")
var getWindowThreadProcessIdProc = user32.NewProc("GetWindowThreadProcessId")
var isWindowVisibleProc = user32.NewProc("IsWindowVisible")

func findGameWindow(pid int) win.HWND {
	if pid <= 0 {
		return 0
	}
	ctx := enumWindowCtx{pid: uint32(pid)}
	cb := syscall.NewCallback(func(hwnd uintptr, lParam uintptr) uintptr {
		c := (*enumWindowCtx)(unsafe.Pointer(lParam))
		var winPID uint32
		getWindowThreadProcessIdProc.Call(hwnd, uintptr(unsafe.Pointer(&winPID)))
		if winPID == c.pid {
			vis, _, _ := isWindowVisibleProc.Call(hwnd)
			if vis != 0 {
				c.hwnd = win.HWND(hwnd)
				return 0
			}
		}
		return 1
	})
	enumWindowsProc.Call(cb, uintptr(unsafe.Pointer(&ctx)))
	return ctx.hwnd
}

func isProcessExited(procHandle windows.Handle) bool {
	if procHandle != 0 && procHandle != windows.InvalidHandle {
		event, err := windows.WaitForSingleObject(procHandle, 0)
		if err == nil && event == windows.WAIT_OBJECT_0 {
			return true
		}
	}
	pid, err := getCachedCS2PID()
	return err != nil || pid == 0
}

func main() {
	enableConsoleColors()
	clearConsoleScreen()
	checkForUpdates()

	setPriorityClass.Call(uintptr(windows.CurrentProcess()), 0x00008000)
	go listenHotkeys()

	screenWidth, _, _ := getSystemMetrics.Call(0)
	screenHeight, _, _ := getSystemMetrics.Call(1)

	cachedScreenWidth = float32(screenWidth)
	cachedScreenHeight = float32(screenHeight)

	hwnd := initWindow(screenWidth, screenHeight)
	if hwnd == 0 {
		logAndSleep("Error creating window", fmt.Errorf("%v", win.GetLastError()))
		return
	}
	globalHWND = hwnd
	defer win.DestroyWindow(hwnd)
	win.ShowWindow(hwnd, win.SW_HIDE)

	win.SetTimer(hwnd, 1, frameDelay, 0)

	var pid uint32
	var err error
	spinnerStep := 0
	const statusWidth = 64
	for {
		pid, err = getCachedCS2PID()
		if err == nil && pid != 0 {
			clearSpinnerLine(statusWidth)
			fmt.Print(consoleText(
				"\x1b[32m[*] cs2.exe bulundu!\x1b[0m\n",
				"\x1b[32m[*] cs2.exe found!\x1b[0m\n",
			))
			break
		}
		printSpinnerLine(
			"\x1b[33m[*] cs2.exe bekleniyor",
			"\x1b[33m[*] Waiting for cs2.exe",
			spinnerStep,
			statusWidth,
		)
		spinnerStep++
		time.Sleep(500 * time.Millisecond)
	}

	var clientDll uintptr
	spinnerStep = 0
	for {
		clientDll, err = getModuleBaseAddress(int(pid), "client.dll")
		if err == nil && clientDll != 0 {
			clearSpinnerLine(statusWidth)
			fmt.Print(consoleText(
				"\x1b[32m[*] client.dll bulundu!\x1b[0m\n",
				"\x1b[32m[*] client.dll found!\x1b[0m\n",
			))
			break
		}
		printSpinnerLine(
			"\x1b[33m[*] client.dll bekleniyor",
			"\x1b[33m[*] Waiting for client.dll",
			spinnerStep,
			statusWidth,
		)
		spinnerStep++
		time.Sleep(500 * time.Millisecond)
	}

	applyAntiOBS()
	win.ShowWindow(hwnd, win.SW_SHOWDEFAULT)

	fmt.Print(consoleText(
		"\x1b[32m[*] Overlay başlatıldı!\x1b[0m\n",
		"\x1b[32m[*] Overlay started!\x1b[0m\n",
	))

	procHandle, err := getProcessHandle(int(pid))
	if err != nil {
		logAndSleep("Error getting process handle", err)
		return
	}
	defer windows.CloseHandle(procHandle)

	hdc := win.GetDC(hwnd)
	if hdc == 0 {
		logAndSleep("Error getting device context", fmt.Errorf("%v", win.GetLastError()))
		return
	}
	globalProcHandle = procHandle
	globalHDC = hdc

	var errCreate error
	bgBrush, _, errCreate = createSolidBrush.Call(uintptr(0x000000))
	if bgBrush == 0 {
		logAndSleep("Error creating brush", errCreate)
		return
	}
	defer deleteObject.Call(bgBrush)

	blueThemePen, _, _ := createPen.Call(win.PS_SOLID, 1, 0xff8e78)
	greenThemePen, _, _ := createPen.Call(win.PS_SOLID, 1, 0x7dff78)
	redThemePen, _, _ := createPen.Call(win.PS_SOLID, 1, 0x7a78ff)
	yellowThemePen, _, _ := createPen.Call(win.PS_SOLID, 1, 0x00d7ff)
	purpleThemePen, _, _ := createPen.Call(win.PS_SOLID, 1, 0x800080)
	cyanThemePen, _, _ := createPen.Call(win.PS_SOLID, 1, 0xffff00)
	whiteThemePen, _, _ := createPen.Call(win.PS_SOLID, 1, 0xffffff)

	themePens = []uintptr{blueThemePen, greenThemePen, redThemePen, yellowThemePen, purpleThemePen, cyanThemePen, whiteThemePen}

	outlinePen, _, _ = createPen.Call(win.PS_SOLID, 1, 0x000000)
	if outlinePen == 0 {
		return
	}
	defer deleteObject.Call(outlinePen)

	armorPen, _, _ = createPen.Call(win.PS_SOLID, 2, 0xffcc00)
	if armorPen == 0 {
		return
	}
	defer deleteObject.Call(armorPen)

	hitmarkerPen, _, _ = createPen.Call(win.PS_SOLID, 2, 0xffffff)
	if hitmarkerPen == 0 {
		return
	}
	defer deleteObject.Call(hitmarkerPen)

	initPenPools()

	if skeletonColorIndex >= len(themePens) {
		skeletonColorIndex = 0
	}
	skeletonColor = themePens[skeletonColorIndex]

	font, _, _ := createFont.Call(14, 0, 0, 0, win.FW_BOLD, 0, 0, 0, win.DEFAULT_CHARSET, win.OUT_DEFAULT_PRECIS, win.CLIP_DEFAULT_PRECIS, win.DEFAULT_QUALITY, win.DEFAULT_PITCH|win.FF_DONTCARE, 0)
	globalFont = font

	offsets := getOffsets()

	var msg win.MSG

	gameHwnd := findGameWindow(int(pid))

	memhdcRaw, _, _ := createCompatibleDC.Call(uintptr(hdc))
	memhdc = win.HDC(memhdcRaw)
	memBitmap = win.CreateCompatibleBitmap(hdc, int32(screenWidth), int32(screenHeight))
	oldMemBitmap, _, _ = selectObject.Call(uintptr(memhdc), uintptr(memBitmap))
	selectObject.Call(uintptr(memhdc), bgBrush)
	selectObject.Call(uintptr(memhdc), font)

	rectFull := win.RECT{Left: 0, Top: 0, Right: int32(screenWidth), Bottom: int32(screenHeight)}
	fillRectProc.Call(uintptr(memhdc), uintptr(unsafe.Pointer(&rectFull)), bgBrush)
	win.BitBlt(hdc, 0, 0, int32(screenWidth), int32(screenHeight), memhdc, 0, 0, win.SRCCOPY)
	gdiFlush.Call()

	targetFrame := time.Duration(frameDelay) * time.Millisecond
	if targetFrame < 4*time.Millisecond {
		targetFrame = 4 * time.Millisecond
	}

	for win.GetMessage(&msg, 0, 0, 0) > 0 {
		win.TranslateMessage(&msg)
		win.DispatchMessage(&msg)

		if isProcessExited(procHandle) {
			cleanupResources(hwnd, hdc, memhdc, memBitmap, oldMemBitmap, bgBrush, font, procHandle, themePens...)
			fmt.Print(consoleText(
				"\n\x1b[33m[*] cs2.exe kapandı. Çıkılıyor...\x1b[0m\n",
				"\n\x1b[33m[*] cs2.exe exited. Exiting...\x1b[0m\n",
			))
			os.Exit(0)
		}

		currentHue = math.Mod(currentHue+4.0, 360)

		if gameHwnd == 0 {
			gameHwnd = findGameWindow(int(pid))
		}

		hwndForeground, _, _ := getForegroundWindow.Call()
		isGameFocused := gameHwnd != 0 && hwndForeground == uintptr(gameHwnd)

		if !isGameFocused {
			if wasFocused {
				fillRectProc.Call(uintptr(memhdc), uintptr(unsafe.Pointer(&rectFull)), bgBrush)
				win.BitBlt(hdc, 0, 0, int32(screenWidth), int32(screenHeight), memhdc, 0, 0, win.SRCCOPY)
				gdiFlush.Call()
				wasFocused = false
			}
			time.Sleep(50 * time.Millisecond)
			continue
		}
		wasFocused = true

		curW, _, _ := getSystemMetrics.Call(0)
		curH, _, _ := getSystemMetrics.Call(1)
		if curW > 0 && curH > 0 && (curW != screenWidth || curH != screenHeight) {
			snowflakes = nil
			screenWidth = curW
			screenHeight = curH
			cachedScreenWidth = float32(screenWidth)
			cachedScreenHeight = float32(screenHeight)
			rectFull = win.RECT{Left: 0, Top: 0, Right: int32(screenWidth), Bottom: int32(screenHeight)}

			newBitmap := win.CreateCompatibleBitmap(hdc, int32(screenWidth), int32(screenHeight))
			if newBitmap != 0 {
				if oldMemBitmap != 0 {
					selectObject.Call(uintptr(memhdc), oldMemBitmap)
				}
				if memBitmap != 0 {
					deleteObject.Call(uintptr(memBitmap))
				}
				memBitmap = newBitmap
				oldMemBitmap, _, _ = selectObject.Call(uintptr(memhdc), uintptr(memBitmap))
				selectObject.Call(uintptr(memhdc), bgBrush)
				selectObject.Call(uintptr(memhdc), font)
			}

			rectFull = win.RECT{Left: 0, Top: 0, Right: int32(screenWidth), Bottom: int32(screenHeight)}
			const swpFlags = 0x0002 | 0x0004 | 0x0010
			setWindowPosProc.Call(
				uintptr(hwnd),
				0,
				0,
				0,
				uintptr(int32(screenWidth)),
				uintptr(int32(screenHeight)),
				uintptr(swpFlags),
			)
		}

		frameStart := time.Now()

		selectObject.Call(uintptr(memhdc), bgBrush)
		selectObject.Call(uintptr(memhdc), font)
		fillRectProc.Call(uintptr(memhdc), uintptr(unsafe.Pointer(&rectFull)), bgBrush)

		if overlayHidden {
			win.BitBlt(hdc, 0, 0, int32(screenWidth), int32(screenHeight), win.HDC(memhdc), 0, 0, win.SRCCOPY)
			gdiFlush.Call()
			elapsed := time.Since(frameStart)
			if elapsed < targetFrame {
				time.Sleep(targetFrame - elapsed)
			}
			continue
		}
		
		drawNewYearSnow(win.HDC(memhdc), int32(screenWidth), int32(screenHeight))

		activeThemePen := themePens[skeletonColorIndex]
		skeletonColor = activeThemePen

		entities := getEntitiesInfo(procHandle, clientDll, screenWidth, screenHeight, offsets)
		for _, entity := range entities {
			if entity.Distance < 0.8 {
				continue
			}
			if entity.Offscreen {
				if arrowRendering {
					arrowColor := win.RGB(255, 80, 80)
					if entity.Distance < 10 {
						arrowColor = win.RGB(255, 45, 45)
					} else if entity.Distance > 25 {
						arrowColor = win.RGB(255, 165, 60)
					}
					drawOffscreenArrow(win.HDC(memhdc), cachedScreenWidth, cachedScreenHeight, entity.OffscreenPos.X, entity.OffscreenPos.Y, entity.Distance, arrowColor)
				}
				continue
			}
			if skeletonRendering {
				drawSkeleton(win.HDC(memhdc), skeletonColor, entity.Bones)
			}
			renderEntityInfo(win.HDC(memhdc), activeThemePen, greenThemePen, outlinePen, activeThemePen, armorPen, entity.Rect, entity.Health, entity.Armor, entity.Name, entity.HeadPos, entity.Distance)
		}
		
		if hitmarkerRendering && time.Since(lastHitTime) < 300*time.Millisecond {
			drawHitmarker(win.HDC(memhdc), hitmarkerPen, screenWidth, screenHeight)
		}

		drawBombTimer(win.HDC(memhdc), procHandle, clientDll, screenWidth, screenHeight, offsets)
		drawInGameMenu(win.HDC(memhdc))

		spectators := getSpectators(procHandle, clientDll, offsets)
		drawSpectatorList(win.HDC(memhdc), spectators)

		var flashPawn uintptr
		if offsets.DwLocalPlayerPawn != 0 {
			if err := read(procHandle, clientDll+offsets.DwLocalPlayerPawn, &flashPawn); err == nil && isValidPtr(flashPawn) {
				localFlashSec := getFlashRemaining(procHandle, flashPawn, offsets)
				if localFlashSec > 0 {
					flashLeft := int32(30)
					if menuOpen {
						flashLeft = int32(392)
					}
					drawFlashBar(win.HDC(memhdc), flashLeft, 115, 210, localFlashSec)
				}
			}
		}

		win.BitBlt(hdc, 0, 0, int32(screenWidth), int32(screenHeight), win.HDC(memhdc), 0, 0, win.SRCCOPY)
		gdiFlush.Call()
		
		elapsed := time.Since(frameStart)
		if elapsed < targetFrame {
			time.Sleep(targetFrame - elapsed)
		} else {
			time.Sleep(time.Millisecond)
		}
	}

	cleanupResources(hwnd, hdc, memhdc, memBitmap, oldMemBitmap, bgBrush, font, procHandle, themePens...)
}

func printSpinnerLine(trBase, enBase string, step int, width int) {
	dots := strings.Repeat(".", (step%4)+1)
	trLine := trBase + dots
	enLine := enBase + dots
	msg := consoleText(trLine, enLine)
	if len(msg) < width {
		msg += strings.Repeat(" ", width-len(msg))
	}
	fmt.Print("\r" + msg)
}

func toggleNewYearTheme() {
	newYearTheme = !newYearTheme
	saveConfig()
}

func clearSpinnerLine(width int) {
	fmt.Print("\r" + strings.Repeat(" ", width) + "\r")
}

func clearConsoleScreen() {
	fmt.Print("\x1b[2J\x1b[3J\x1b[H")
}
