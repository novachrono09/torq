package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"flag"
	"fmt"
	"html"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"golang.org/x/term"
)

func init() {
	// Android/Termux does not provide /etc/resolv.conf.
	// Providing a fallback DNS resolver ensures cross-compiled Go binaries
	// can resolve domain names out-of-the-box on any Android device.
	if _, err := os.Stat("/etc/resolv.conf"); os.IsNotExist(err) {
		net.DefaultResolver = &net.Resolver{
			PreferGo: true,
			Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
				d := net.Dialer{Timeout: 3 * time.Second}
				for _, dns := range []string{"1.1.1.1:53", "8.8.8.8:53", "9.9.9.9:53"} {
					if conn, err := d.DialContext(ctx, "udp", dns); err == nil {
						return conn, nil
					}
				}
				return d.DialContext(ctx, network, address)
			},
		}
	}
}

const (
	Version           = "2.1.0"
	RPCPort           = 6800
	RPCSecret         = "torq_secret_session"
	StreamPort        = 3030
	StreamGatewayPort = 8888
)

// ANSI Styling for fallback terminal output
const (
	Bold      = "\033[1m"
	Green     = "\033[32m"
	Cyan      = "\033[36m"
	Yellow    = "\033[33m"
	Red       = "\033[31m"
	Magenta   = "\033[35m"
	Blue      = "\033[34m"
	White     = "\033[37m"
	Dim       = "\033[2m"
	Reset     = "\033[0m"
	ClearLine = "\033[K"
	ClearScrn = "\033[2J\033[H"
	MoveTop   = "\033[H"
	HlBg      = "\033[44;97;1m"
	HlArrow   = "\033[1m\033[36m▶\033[0m"
)

var topTrackers = []string{
	"http://tracker.opentrackr.org:1337/announce",
	"udp://tracker.opentrackr.org:1337/announce",
	"udp://open.stealth.si:80/announce",
	"udp://tracker.torrent.eu.org:451/announce",
	"udp://open.demonii.com:1337/announce",
	"http://tracker.qu.ax:6969/announce",
	"udp://tracker.dler.org:6969/announce",
	"udp://explodie.org:6969/announce",
	"udp://tracker.openbittorrent.com:6969/announce",
	"udp://tracker.bittor.pw:1337/announce",
	"udp://public.popcorn-tracker.org:6969/announce",
}

var qualityOrder = []string{
	"Highest Quality (4K / UHD / Remux)",
	"High Quality (1080p / FHD / BD)",
	"Medium Quality (720p / HD)",
	"Low Quality (480p / SD / CAM)",
	"Standard / General Media",
}

var qualityShort = map[string]string{
	"Highest Quality (4K / UHD / Remux)": "4K / Remux",
	"High Quality (1080p / FHD / BD)":   "1080p FHD",
	"Medium Quality (720p / HD)":        "720p HD",
	"Low Quality (480p / SD / CAM)":     "480p SD",
	"Standard / General Media":          "General",
}

var qualityColors = map[string]string{
	"Highest Quality (4K / UHD / Remux)": "\033[1;35m",
	"High Quality (1080p / FHD / BD)":   "\033[1;32m",
	"Medium Quality (720p / HD)":        "\033[1;33m",
	"Low Quality (480p / SD / CAM)":     "\033[1;31m",
	"Standard / General Media":          "\033[1;36m",
}

type TorrentItem struct {
	Title    string `json:"title"`
	Source   string `json:"source"`
	Seeders  int    `json:"seeders"`
	Leechers int    `json:"leechers"`
	Size     string `json:"size"`
	RawSize  int64  `json:"raw_size"`
	Category string `json:"category"`
	Tier     string `json:"tier"`
	Magnet   string `json:"magnet"`
	Codec    string `json:"codec,omitempty"`
}

var videoExts = map[string]bool{
	".mp4":  true,
	".mkv":  true,
	".avi":  true,
	".mov":  true,
	".wmv":  true,
	".webm": true,
	".flv":  true,
	".m4v":  true,
	".ts":   true,
	".m2ts": true,
}

type StreamVideoFile struct {
	Index  int    `json:"index"`
	Name   string `json:"name"`
	Length int64  `json:"length"`
}

type RqbitStreamStats struct {
	State         string `json:"state"`
	ProgressBytes int64  `json:"progress_bytes"`
	TotalBytes    int64  `json:"total_bytes"`
	Live          *struct {
		Snapshot struct {
			DownloadedBytes int64 `json:"downloaded_and_checked_bytes"`
			PeerStats       struct {
				Live       int `json:"live"`
				Connecting int `json:"connecting"`
			} `json:"peer_stats"`
		} `json:"snapshot"`
		DownloadSpeed struct {
			HumanReadable string `json:"human_readable"`
		} `json:"download_speed"`
		UploadSpeed struct {
			HumanReadable string `json:"human_readable"`
		} `json:"upload_speed"`
	} `json:"live"`
}

// ========== FORMATTING & UTILITIES ==========

func formatBytes(b int64) string {
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case b >= gb:
		return fmt.Sprintf("%.2f GiB", float64(b)/float64(gb))
	case b >= mb:
		return fmt.Sprintf("%.1f MiB", float64(b)/float64(mb))
	case b >= kb:
		return fmt.Sprintf("%.1f KiB", float64(b)/float64(kb))
	default:
		return fmt.Sprintf("%d B", b)
	}
}

func formatSpeed(bps int64) string {
	const (
		kb = 1024
		mb = 1024 * kb
	)
	switch {
	case bps >= mb:
		return fmt.Sprintf("%.2f MiB/s", float64(bps)/float64(mb))
	case bps >= kb:
		return fmt.Sprintf("%.1f KiB/s", float64(bps)/float64(kb))
	default:
		return fmt.Sprintf("%d B/s", bps)
	}
}

func formatTime(seconds int64) string {
	if seconds <= 0 || seconds > 86400*30 {
		return "--:--"
	}
	m := seconds / 60
	s := seconds % 60
	h := m / 60
	m = m % 60
	if h > 0 {
		return fmt.Sprintf("%dh %02dm", h, m)
	}
	return fmt.Sprintf("%02dm %02ds", m, s)
}

var (
	reLow    = regexp.MustCompile(`(?i)\b(480p|360p|240p|dvdrip|camrip|hdcam|telesync|telecine|vcd|cam|ts|tc)\b`)
	reHigh4k = regexp.MustCompile(`(?i)\b(2160p|4k|uhd|remux|bdremux)\b`)
	reHigh1k = regexp.MustCompile(`(?i)\b(1080p|fhd|1080i)\b`)
	reMed720 = regexp.MustCompile(`(?i)\b(720p|hdrip|hdtv|720i)\b`)
	reBDSub  = regexp.MustCompile(`(?i)\b(720p|480p)\b`)
)

func detectQualityTier(title string) string {
	t := strings.ToLower(title)
	if reLow.MatchString(t) {
		return "Low Quality (480p / SD / CAM)"
	}
	if reHigh4k.MatchString(t) {
		return "Highest Quality (4K / UHD / Remux)"
	}
	if reHigh1k.MatchString(t) {
		return "High Quality (1080p / FHD / BD)"
	}
	if (strings.Contains(t, "bluray") || strings.Contains(t, "bdrip") || strings.Contains(t, "blu-ray")) && !reBDSub.MatchString(t) {
		return "High Quality (1080p / FHD / BD)"
	}
	if reMed720.MatchString(t) {
		return "Medium Quality (720p / HD)"
	}
	return "Standard / General Media"
}

func detectCodec(title string) string {
	low := strings.ToLower(title)
	if strings.Contains(low, "av1") {
		return "AV1"
	}
	if strings.Contains(low, "hevc") || strings.Contains(low, "x265") || strings.Contains(low, "h265") || strings.Contains(low, "h.265") {
		return "HEVC (x265)"
	}
	if strings.Contains(low, "x264") || strings.Contains(low, "h264") || strings.Contains(low, "h.264") || strings.Contains(low, "avc") {
		return "AVC (x264)"
	}
	return "Standard"
}

func injectTrackers(magnetURI, title string) string {
	if !strings.HasPrefix(magnetURI, "magnet:?") {
		return magnetURI
	}
	var trParts []string
	for _, tr := range topTrackers {
		trParts = append(trParts, "tr="+url.QueryEscape(tr))
	}
	trParams := strings.Join(trParts, "&")
	dn := ""
	if title != "" && !strings.Contains(magnetURI, "&dn=") {
		dn = "&dn=" + url.QueryEscape(title)
	}
	return magnetURI + dn + "&" + trParams
}

func cleanURLFileName(name string) string {
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(filepath.Base(name), ext)
	reg := regexp.MustCompile(`[^a-zA-Z0-9_\-\.]+`)
	safeBase := reg.ReplaceAllString(base, "_")
	safeBase = strings.Trim(safeBase, "_")
	if safeBase == "" {
		safeBase = "stream"
	}
	if ext == "" {
		ext = ".mp4"
	}
	return safeBase + ext
}

func getOutboundIP() string {
	conn, err := net.Dial("udp", "8.8.8.8:80")
	if err != nil {
		return ""
	}
	defer conn.Close()
	localAddr := conn.LocalAddr().(*net.UDPAddr)
	return localAddr.IP.String()
}

func getTerminalSize(fd int) (int, int) {
	cols, lines, err := term.GetSize(fd)
	if err != nil || cols <= 0 {
		return 80, 24
	}
	return cols, lines
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) > maxRunes {
		return string(r[:maxRunes-1]) + "…"
	}
	return s
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func getItemsPerPage(height int, showFilter bool) int {
	topH := 2
	if showFilter {
		topH = 3
	}
	paneHeight := height - 3 - topH
	usableLines := paneHeight - 2
	return max(3, (usableLines-1)/2)
}

func copyToClipboard(text string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
	defer cancel()

	if runtime.GOOS == "windows" {
		if _, err := exec.LookPath("clip"); err == nil {
			cmd := exec.CommandContext(ctx, "clip")
			cmd.Stdin = strings.NewReader(text)
			if cmd.Run() == nil {
				return true
			}
		}
		return false
	}

	if _, err := exec.LookPath("termux-clipboard-set"); err == nil {
		cmd := exec.CommandContext(ctx, "termux-clipboard-set")
		cmd.Stdin = strings.NewReader(text)
		if cmd.Run() == nil {
			return true
		}
	}
	if _, err := exec.LookPath("wl-copy"); err == nil {
		cmd := exec.CommandContext(ctx, "wl-copy")
		cmd.Stdin = strings.NewReader(text)
		if cmd.Run() == nil {
			return true
		}
	}
	if _, err := exec.LookPath("xclip"); err == nil {
		cmd := exec.CommandContext(ctx, "xclip", "-selection", "clipboard")
		cmd.Stdin = strings.NewReader(text)
		if cmd.Run() == nil {
			return true
		}
	}
	if _, err := exec.LookPath("pbcopy"); err == nil {
		cmd := exec.CommandContext(ctx, "pbcopy")
		cmd.Stdin = strings.NewReader(text)
		if cmd.Run() == nil {
			return true
		}
	}
	return false
}

func sendNotification(title, message string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
		defer cancel()
		if _, err := exec.LookPath("termux-notification"); err == nil {
			_ = exec.CommandContext(ctx, "termux-notification", "--title", title, "--content", message, "--priority", "high").Run()
			return
		}
		if _, err := exec.LookPath("notify-send"); err == nil {
			_ = exec.CommandContext(ctx, "notify-send", title, message).Run()
			return
		}
	}()
}

func openPath(target string) {
	if runtime.GOOS == "windows" {
		_ = exec.Command("cmd", "/c", "start", "", target).Start()
		return
	}
	if _, err := exec.LookPath("termux-open"); err == nil {
		_ = exec.Command("termux-open", target).Start()
		return
	}
	if _, err := exec.LookPath("xdg-open"); err == nil {
		_ = exec.Command("xdg-open", target).Start()
		return
	}
	if _, err := exec.LookPath("open"); err == nil {
		_ = exec.Command("open", target).Start()
		return
	}
}

func openVideoPlayer(streamURL string) {
	if runtime.GOOS == "windows" {
		if _, err := exec.LookPath("mpv"); err == nil {
			_ = exec.Command("mpv", streamURL).Start()
			return
		}
		if _, err := exec.LookPath("vlc"); err == nil {
			_ = exec.Command("vlc", streamURL).Start()
			return
		}
		_ = exec.Command("cmd", "/c", "start", "", streamURL).Start()
		return
	}
	if _, err := exec.LookPath("am"); err == nil {
		_ = exec.Command("am", "start", "-a", "android.intent.action.VIEW", "-d", streamURL, "-t", "video/*").Start()
		return
	}
	if _, err := exec.LookPath("termux-open-url"); err == nil {
		_ = exec.Command("termux-open-url", streamURL).Start()
		return
	}
	if _, err := exec.LookPath("xdg-open"); err == nil {
		_ = exec.Command("xdg-open", streamURL).Start()
		return
	}
}

func getDownloadsDir() string {
	home, _ := os.UserHomeDir()
	candidates := []string{
		"/sdcard/Download",
		filepath.Join(home, "storage/downloads"),
		filepath.Join(home, "Downloads"),
	}
	for _, p := range candidates {
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			if isDirWritable(p) {
				return p
			}
		}
	}
	cwd, _ := os.Getwd()
	return cwd
}

// ========== MULTI-TRACKER SCRAPERS ==========

func searchTPB(ctx context.Context, query string) []TorrentItem {
	endpoint := "https://apibay.org/q.php?q=" + url.QueryEscape(query)
	req, err := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Linux; Android 14) Chrome/144.0.0.0 Mobile Safari/537.36")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil
	}

	var rawList []map[string]interface{}
	if err := json.Unmarshal(body, &rawList); err != nil {
		return nil
	}

	var results []TorrentItem
	for _, item := range rawList {
		name, _ := item["name"].(string)
		if name == "" || name == "No results returned" {
			continue
		}
		name = html.UnescapeString(name)
		infoHash, _ := item["info_hash"].(string)
		catID, _ := item["category"].(string)

		var rawSize int64
		switch v := item["size"].(type) {
		case string:
			rawSize, _ = strconv.ParseInt(v, 10, 64)
		case float64:
			rawSize = int64(v)
		}

		var seeders int
		switch v := item["seeders"].(type) {
		case string:
			s, _ := strconv.Atoi(v)
			seeders = s
		case float64:
			seeders = int(v)
		}

		var leechers int
		switch v := item["leechers"].(type) {
		case string:
			l, _ := strconv.Atoi(v)
			leechers = l
		case float64:
			leechers = int(v)
		}

		tier := detectQualityTier(name)
		baseMagnet := fmt.Sprintf("magnet:?xt=urn:btih:%s&dn=%s", infoHash, url.QueryEscape(name))
		magnet := injectTrackers(baseMagnet, name)

		results = append(results, TorrentItem{
			Title:    name,
			Source:   "ThePirateBay",
			Seeders:  seeders,
			Leechers: leechers,
			Size:     formatBytes(rawSize),
			RawSize:  rawSize,
			Category: fmt.Sprintf("TPB (%s)", catID),
			Tier:     tier,
			Magnet:   magnet,
			Codec:    detectCodec(name),
		})
	}
	return results
}

type NyaaRSS struct {
	Channel struct {
		Items []struct {
			Title    string `xml:"title"`
			Seeders  string `xml:"seeders"`
			Leechers string `xml:"leechers"`
			InfoHash string `xml:"infoHash"`
			Size     string `xml:"size"`
			Category string `xml:"category"`
		} `xml:"item"`
	} `xml:"channel"`
}

func searchNyaa(ctx context.Context, query string) []TorrentItem {
	endpoint := fmt.Sprintf("https://nyaa.si/?page=rss&q=%s&s=seeders&o=desc", url.QueryEscape(query))
	req, err := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Linux; Android 14) Chrome/144.0.0.0 Mobile Safari/537.36")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil
	}

	var rss NyaaRSS
	if err := xml.Unmarshal(body, &rss); err != nil {
		return nil
	}

	var results []TorrentItem
	for _, it := range rss.Channel.Items {
		title := html.UnescapeString(it.Title)
		if title == "" {
			title = "Untitled"
		}
		sVal, _ := strconv.Atoi(it.Seeders)
		lVal, _ := strconv.Atoi(it.Leechers)
		sizeStr := it.Size
		if sizeStr == "" {
			sizeStr = "N/A"
		}
		catStr := it.Category
		if catStr == "" {
			catStr = "Anime"
		}
		tier := detectQualityTier(title)

		var magnet string
		if it.InfoHash != "" {
			baseMagnet := fmt.Sprintf("magnet:?xt=urn:btih:%s&dn=%s", it.InfoHash, url.QueryEscape(title))
			magnet = injectTrackers(baseMagnet, title)
		}

		results = append(results, TorrentItem{
			Title:    title,
			Source:   "Nyaa",
			Seeders:  sVal,
			Leechers: lVal,
			Size:     sizeStr,
			RawSize:  0,
			Category: catStr,
			Tier:     tier,
			Magnet:   magnet,
			Codec:    detectCodec(title),
		})
	}
	return results
}

type YTSResponse struct {
	Status string `json:"status"`
	Data   struct {
		MovieCount int `json:"movie_count"`
		Movies     []struct {
			Title    string `json:"title"`
			Year     int    `json:"year"`
			Torrents []struct {
				Hash      string `json:"hash"`
				Quality   string `json:"quality"`
				Type      string `json:"type"`
				Seeds     int    `json:"seeds"`
				Peers     int    `json:"peers"`
				Size      string `json:"size"`
				SizeBytes int64  `json:"size_bytes"`
			} `json:"torrents"`
		} `json:"movies"`
	} `json:"data"`
}

func searchYTS(ctx context.Context, query string) []TorrentItem {
	mirrors := []string{
		"https://yts.lt/api/v2/list_movies.json?query_term=",
		"https://yts.bz/api/v2/list_movies.json?query_term=",
	}

	client := &http.Client{Timeout: 8 * time.Second}

	for _, endpoint := range mirrors {
		target := endpoint + url.QueryEscape(query)
		req, err := http.NewRequestWithContext(ctx, "GET", target, nil)
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/120.0.0.0")

		resp, err := client.Do(req)
		if err != nil || resp.StatusCode != http.StatusOK {
			if resp != nil {
				resp.Body.Close()
			}
			continue
		}

		var yr YTSResponse
		err = json.NewDecoder(resp.Body).Decode(&yr)
		resp.Body.Close()
		if err != nil || len(yr.Data.Movies) == 0 {
			continue
		}

		var results []TorrentItem
		for _, m := range yr.Data.Movies {
			for _, t := range m.Torrents {
				title := fmt.Sprintf("%s (%d) [%s] [%s]", m.Title, m.Year, t.Quality, strings.ToUpper(t.Type))
				tier := detectQualityTier(title)
				if strings.Contains(strings.ToLower(t.Quality), "2160p") || strings.Contains(strings.ToLower(t.Quality), "4k") {
					tier = "Highest Quality (4K / UHD / Remux)"
				} else if strings.Contains(strings.ToLower(t.Quality), "1080p") {
					tier = "High Quality (1080p / FHD / BD)"
				} else if strings.Contains(strings.ToLower(t.Quality), "720p") {
					tier = "Medium Quality (720p / HD)"
				}

				baseMag := fmt.Sprintf("magnet:?xt=urn:btih:%s&dn=%s", t.Hash, url.QueryEscape(title))
				mag := injectTrackers(baseMag, title)

				results = append(results, TorrentItem{
					Title:    title,
					Source:   "YTS",
					Seeders:  t.Seeds,
					Leechers: t.Peers,
					Size:     t.Size,
					RawSize:  t.SizeBytes,
					Category: "Movies",
					Tier:     tier,
					Magnet:   mag,
					Codec:    detectCodec(title),
				})
			}
		}
		if len(results) > 0 {
			return results
		}
	}
	return nil
}

type AnimeToshoItem struct {
	ID        int64  `json:"id"`
	Title     string `json:"title"`
	MagnetURI string `json:"magnet_uri"`
	Seeders   int    `json:"seeders"`
	Leechers  int    `json:"leechers"`
	TotalSize int64  `json:"total_size"`
}

func searchAnimeTosho(ctx context.Context, query string) []TorrentItem {
	target := "https://feed.animetosho.org/json?q=" + url.QueryEscape(query)
	req, err := http.NewRequestWithContext(ctx, "GET", target, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/120.0.0.0")

	client := &http.Client{Timeout: 8 * time.Second}
	resp, err := client.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil {
			resp.Body.Close()
		}
		return nil
	}
	defer resp.Body.Close()

	var items []AnimeToshoItem
	if err := json.NewDecoder(resp.Body).Decode(&items); err != nil {
		return nil
	}

	var results []TorrentItem
	for _, it := range items {
		if it.Title == "" || it.MagnetURI == "" {
			continue
		}
		title := html.UnescapeString(it.Title)
		tier := detectQualityTier(title)
		mag := injectTrackers(it.MagnetURI, title)

		results = append(results, TorrentItem{
			Title:    title,
			Source:   "AnimeTosho",
			Seeders:  it.Seeders,
			Leechers: it.Leechers,
			Size:     formatBytes(it.TotalSize),
			RawSize:  it.TotalSize,
			Category: "Anime",
			Tier:     tier,
			Magnet:   mag,
			Codec:    detectCodec(title),
		})
	}
	return results
}

func performSearch(queryStr, sourceFlag string) []TorrentItem {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()

	var wg sync.WaitGroup
	var rawResults []TorrentItem
	var mu sync.Mutex

	src := strings.ToLower(sourceFlag)
	if src == "all" || src == "tpb" || src == "thepiratebay" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			items := searchTPB(ctx, queryStr)
			mu.Lock()
			rawResults = append(rawResults, items...)
			mu.Unlock()
		}()
	}

	if src == "all" || src == "yts" || src == "yify" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			items := searchYTS(ctx, queryStr)
			mu.Lock()
			rawResults = append(rawResults, items...)
			mu.Unlock()
		}()
	}

	if src == "all" || src == "nyaa" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			items := searchNyaa(ctx, queryStr)
			mu.Lock()
			rawResults = append(rawResults, items...)
			mu.Unlock()
		}()
	}

	if src == "all" || src == "tosho" || src == "animetosho" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			items := searchAnimeTosho(ctx, queryStr)
			mu.Lock()
			rawResults = append(rawResults, items...)
			mu.Unlock()
		}()
	}

	wg.Wait()

	// Deduplicate items with identical info_hashes across multi-trackers
	seenHashes := make(map[string]bool)
	var dedupedResults []TorrentItem
	for _, it := range rawResults {
		key := it.Magnet
		if idx := strings.Index(key, "xt=urn:btih:"); idx != -1 {
			hashPart := key[idx+12:]
			if ampersand := strings.Index(hashPart, "&"); ampersand != -1 {
				hashPart = hashPart[:ampersand]
			}
			key = strings.ToLower(hashPart)
		}
		if key != "" && seenHashes[key] {
			continue
		}
		if key != "" {
			seenHashes[key] = true
		}
		dedupedResults = append(dedupedResults, it)
	}
	return dedupedResults
}

// ========== ARIA2 RPC & BANDWIDTH LIMITS ==========

type AriaTask struct {
	GID             string   `json:"gid"`
	Status          string   `json:"status"`
	TotalLength     string   `json:"totalLength"`
	CompletedLength string   `json:"completedLength"`
	DownloadSpeed   string   `json:"downloadSpeed"`
	NumSeeders      string   `json:"numSeeders"`
	Connections     string   `json:"connections"`
	ErrorMessage    string   `json:"errorMessage"`
	ErrorCode       string   `json:"errorCode"`
	FollowedBy      []string `json:"followedBy"`
	Following       string   `json:"following"`
	Bittorrent      *struct {
		Info *struct {
			Name string `json:"name"`
		} `json:"info"`
	} `json:"bittorrent"`
	Files []struct {
		Path   string `json:"path"`
		Length string `json:"length"`
	} `json:"files"`
}

func ariaRPC(method string, params []interface{}) (json.RawMessage, error) {
	allParams := append([]interface{}{"token:" + RPCSecret}, params...)
	payload := map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      "torq",
		"method":  method,
		"params":  allParams,
	}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/jsonrpc", RPCPort), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 1500 * time.Millisecond}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var rpcResp struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rpcResp); err != nil {
		return nil, err
	}
	if rpcResp.Error != nil {
		return nil, fmt.Errorf("%s", rpcResp.Error.Message)
	}
	return rpcResp.Result, nil
}

type TorqConfig struct {
	MaxDownloadLimit string `json:"max_download_limit"`
	MaxUploadLimit   string `json:"max_upload_limit"`
}

func getTorqConfigPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "torq", "config.json")
}

func loadTorqConfig() TorqConfig {
	cfg := TorqConfig{
		MaxDownloadLimit: "0",
		MaxUploadLimit:   "0",
	}
	p := getTorqConfigPath()
	data, err := os.ReadFile(p)
	if err == nil {
		_ = json.Unmarshal(data, &cfg)
	}
	if cfg.MaxDownloadLimit == "" {
		cfg.MaxDownloadLimit = "0"
	}
	if cfg.MaxUploadLimit == "" {
		cfg.MaxUploadLimit = "0"
	}
	return cfg
}

func saveTorqConfig(cfg TorqConfig) error {
	p := getTorqConfigPath()
	_ = os.MkdirAll(filepath.Dir(p), 0755)
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, data, 0644)
}

func ensureAriaDaemon(destDir string) {
	if _, err := exec.LookPath("aria2c"); err != nil {
		fmt.Printf("\r\n%s[!] 'aria2c' is not installed.%s\r\nPlease install it using: pkg install aria2 (or sudo apt install aria2)\r\n", Red, Reset)
		return
	}

	cfg := loadTorqConfig()
	trackersArg := strings.Join(topTrackers, ",")

	// 1. Check if aria2 daemon is already running
	if raw, err := ariaRPC("aria2.getGlobalOption", nil); err == nil {
		var opts map[string]string
		if json.Unmarshal(raw, &opts) == nil {
			if opts["enable-dht"] == "true" {
				_, _ = ariaRPC("aria2.changeGlobalOption", []interface{}{
					map[string]string{
						"dir":                        destDir,
						"bt-tracker":                 trackersArg,
						"max-overall-download-limit": cfg.MaxDownloadLimit,
						"max-overall-upload-limit":   cfg.MaxUploadLimit,
					},
				})
				return
			}
		}
	}

	// 2. Kill stale aria2c
	_ = exec.Command("pkill", "-9", "aria2c").Run()
	time.Sleep(200 * time.Millisecond)

	// 3. Launch aria2c
	cmd := exec.Command("aria2c",
		"--enable-rpc=true",
		fmt.Sprintf("--rpc-listen-port=%d", RPCPort),
		fmt.Sprintf("--rpc-secret=%s", RPCSecret),
		fmt.Sprintf("--dir=%s", destDir),
		fmt.Sprintf("--max-overall-download-limit=%s", cfg.MaxDownloadLimit),
		fmt.Sprintf("--max-overall-upload-limit=%s", cfg.MaxUploadLimit),
		"--seed-time=0",
		"--file-allocation=none",
		"--bt-max-peers=120",
		"--bt-request-peer-speed-limit=0",
		"--max-connection-per-server=16",
		"--split=16",
		"--min-split-size=1M",
		"--piece-length=1M",
		"--enable-dht=true",
		"--enable-dht6=true",
		"--dht-listen-port=6881-6999",
		"--listen-port=6881-6999",
		"--dht-entry-point=dht.transmissionbt.com:6881",
		"--bt-enable-lpd=true",
		"--enable-peer-exchange=true",
		"--follow-torrent=mem",
		fmt.Sprintf("--bt-tracker=%s", trackersArg),
		"--async-dns=false",
		"--summary-interval=0",
		"--quiet=true",
		"--daemon=true",
	)
	_ = cmd.Run()
	time.Sleep(400 * time.Millisecond)
}

func addMagnet(magnet, destDir string) (string, error) {
	opts := map[string]string{
		"dir":       destDir,
		"seed-time": "0",
	}
	raw, err := ariaRPC("aria2.addUri", []interface{}{[]string{magnet}, opts})
	if err != nil {
		return "", err
	}
	var gid string
	_ = json.Unmarshal(raw, &gid)
	return gid, nil
}

func getActiveTasks() []AriaTask {
	var results []AriaTask
	parseTasks := func(raw json.RawMessage) []AriaTask {
		var list []AriaTask
		_ = json.Unmarshal(raw, &list)
		return list
	}
	if raw, err := ariaRPC("aria2.tellActive", nil); err == nil {
		results = append(results, parseTasks(raw)...)
	}
	if raw, err := ariaRPC("aria2.tellWaiting", []interface{}{0, 20}); err == nil {
		results = append(results, parseTasks(raw)...)
	}
	return results
}

func getTaskDisplayName(t AriaTask) string {
	if t.Bittorrent != nil && t.Bittorrent.Info != nil && t.Bittorrent.Info.Name != "" {
		return t.Bittorrent.Info.Name
	}
	if len(t.Files) > 0 && t.Files[0].Path != "" {
		p := t.Files[0].Path
		if strings.HasPrefix(p, "[METADATA]") {
			clean := strings.TrimPrefix(p, "[METADATA]")
			if unesc, err := url.QueryUnescape(clean); err == nil {
				return unesc
			}
			return clean
		}
		return filepath.Base(p)
	}
	return "Active Torrent"
}

func parseSpeedLimit(s string) (string, error) {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" || s == "0" || s == "none" || s == "off" || s == "unlimited" || s == "max" {
		return "0", nil
	}
	s = strings.TrimSuffix(s, "/s")
	s = strings.TrimSuffix(s, "ps")
	s = strings.TrimSuffix(s, "b")
	s = strings.TrimSuffix(s, "i")

	if strings.HasSuffix(s, "k") {
		val := strings.TrimSuffix(s, "k")
		if _, err := strconv.ParseFloat(val, 64); err == nil {
			return strings.ToUpper(val) + "K", nil
		}
	}
	if strings.HasSuffix(s, "m") {
		val := strings.TrimSuffix(s, "m")
		if _, err := strconv.ParseFloat(val, 64); err == nil {
			return strings.ToUpper(val) + "M", nil
		}
	}
	if strings.HasSuffix(s, "g") {
		val := strings.TrimSuffix(s, "g")
		if _, err := strconv.ParseFloat(val, 64); err == nil {
			return strings.ToUpper(val) + "G", nil
		}
	}
	if _, err := strconv.ParseInt(s, 10, 64); err == nil {
		return s, nil
	}
	return "", fmt.Errorf("invalid speed limit '%s'. Examples: 2M, 500K, 0", s)
}

func formatSpeedBadge(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || s == "0" {
		return fmt.Sprintf("%sUnlimited%s (0)", Green, Reset)
	}
	if b, err := strconv.ParseInt(s, 10, 64); err == nil && b > 0 {
		return fmt.Sprintf("%s%s%s", Yellow, formatSpeed(b), Reset)
	}
	return fmt.Sprintf("%s%s/s%s", Yellow, s, Reset)
}

func handleLimitCommand(downArg, upArg string) {
	ensureAriaDaemon(getDownloadsDir())
	cfg := loadTorqConfig()

	if downArg == "" && upArg == "" {
		liveDown := cfg.MaxDownloadLimit
		liveUp := cfg.MaxUploadLimit
		if raw, err := ariaRPC("aria2.getGlobalOption", nil); err == nil {
			var opts map[string]string
			if json.Unmarshal(raw, &opts) == nil {
				if d, ok := opts["max-overall-download-limit"]; ok && d != "" {
					liveDown = d
				}
				if u, ok := opts["max-overall-upload-limit"]; ok && u != "" {
					liveUp = u
				}
			}
		}

		fmt.Printf("\r\n%s%s⚡ TORQ BANDWIDTH LIMITER%s\r\n", Bold, Cyan, Reset)
		fmt.Printf("%s━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━%s\r\n", Dim, Reset)
		fmt.Printf("  %sDownload Cap:%s  %s\r\n", Bold, Reset, formatSpeedBadge(liveDown))
		fmt.Printf("  %sUpload Cap:  %s  %s\r\n", Bold, Reset, formatSpeedBadge(liveUp))
		fmt.Printf("%s━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━%s\r\n", Dim, Reset)
		fmt.Printf(" %sUsage:%s\r\n", Bold, Reset)
		fmt.Printf("   torq limit <speed>       %s(e.g., torq limit 2M, torq limit 500K)%s\r\n", Dim, Reset)
		fmt.Printf("   torq limit <down> <up>   %s(e.g., torq limit 3M 500K)%s\r\n", Dim, Reset)
		fmt.Printf("   torq limit 0             %s(Remove all caps / Full unlimited speed)%s\r\n\r\n", Dim, Reset)
		return
	}

	parsedDown, err := parseSpeedLimit(downArg)
	if err != nil {
		fmt.Printf("\r\n%s✖ %v%s\r\n\r\n", Red, err, Reset)
		return
	}

	parsedUp := cfg.MaxUploadLimit
	if upArg != "" {
		u, err := parseSpeedLimit(upArg)
		if err != nil {
			fmt.Printf("\r\n%s✖ %v%s\r\n\r\n", Red, err, Reset)
			return
		}
		parsedUp = u
	}

	changeOpts := map[string]string{
		"max-overall-download-limit": parsedDown,
		"max-overall-upload-limit":   parsedUp,
	}
	_, err = ariaRPC("aria2.changeGlobalOption", []interface{}{changeOpts})
	if err != nil {
		fmt.Printf("\r\n%s✖ Failed communicating with aria2 daemon: %v%s\r\n\r\n", Red, err, Reset)
		return
	}

	cfg.MaxDownloadLimit = parsedDown
	cfg.MaxUploadLimit = parsedUp
	_ = saveTorqConfig(cfg)

	fmt.Printf("\r\n%s%s⚡ TORQ BANDWIDTH LIMITER UPDATED%s\r\n", Bold, Green, Reset)
	fmt.Printf("%s━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━%s\r\n", Dim, Reset)
	fmt.Printf("  %s✔ Download Cap:%s  %s\r\n", Bold, Reset, formatSpeedBadge(parsedDown))
	fmt.Printf("  %s✔ Upload Cap:  %s  %s\r\n", Bold, Reset, formatSpeedBadge(parsedUp))
	fmt.Printf("%s━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━%s\r\n", Dim, Reset)
	if parsedDown != "0" {
		fmt.Printf(" Active and future background downloads will respect this limit.\r\n")
		fmt.Printf(" %sTo remove limit anytime: torq limit 0%s\r\n\r\n", Dim, Reset)
	} else {
		fmt.Printf(" Speed limits removed. Downloading at maximum connection rate!\r\n\r\n")
	}
}

func pauseDownloads(target string) {
	ensureAriaDaemon(getDownloadsDir())
	active := getActiveTasks()
	if len(active) == 0 {
		fmt.Printf("%sNo active downloads to pause.%s\n", Yellow, Reset)
		return
	}
	if target == "all" || target == "" {
		_, _ = ariaRPC("aria2.pauseAll", nil)
		fmt.Printf("%s✔ Paused all active downloads.%s\n", Green, Reset)
		return
	}
	num, err := strconv.Atoi(target)
	if err == nil && num >= 1 && num <= len(active) {
		t := active[num-1]
		_, _ = ariaRPC("aria2.pause", []interface{}{t.GID})
		fmt.Printf("%s✔ Paused download #%d.%s\n", Green, num, Reset)
		return
	}
	fmt.Printf("%sInvalid download index: %s%s\n", Red, target, Reset)
}

func resumeDownloads(target string) {
	ensureAriaDaemon(getDownloadsDir())
	active := getActiveTasks()
	if len(active) == 0 {
		fmt.Printf("%sNo downloads to resume.%s\n", Yellow, Reset)
		return
	}
	if target == "all" || target == "" {
		_, _ = ariaRPC("aria2.unpauseAll", nil)
		fmt.Printf("%s✔ Resumed all downloads.%s\n", Green, Reset)
		return
	}
	num, err := strconv.Atoi(target)
	if err == nil && num >= 1 && num <= len(active) {
		t := active[num-1]
		_, _ = ariaRPC("aria2.unpause", []interface{}{t.GID})
		fmt.Printf("%s✔ Resumed download #%d.%s\n", Green, num, Reset)
		return
	}
	fmt.Printf("%sInvalid download index: %s%s\n", Red, target, Reset)
}

func cancelDownloads(target string) {
	ensureAriaDaemon(getDownloadsDir())
	active := getActiveTasks()
	if len(active) == 0 {
		fmt.Printf("%sNo active downloads to cancel.%s\n", Yellow, Reset)
		return
	}
	if target == "all" || target == "" {
		for _, t := range active {
			_, _ = ariaRPC("aria2.remove", []interface{}{t.GID})
		}
		_, _ = ariaRPC("aria2.purgeDownloadResult", nil)
		fmt.Printf("%s✔ Cancelled all active downloads.%s\n", Green, Reset)
		return
	}
	num, err := strconv.Atoi(target)
	if err == nil && num >= 1 && num <= len(active) {
		t := active[num-1]
		_, _ = ariaRPC("aria2.remove", []interface{}{t.GID})
		_, _ = ariaRPC("aria2.purgeDownloadResult", nil)
		fmt.Printf("%s✔ Cancelled download #%d.%s\n", Green, num, Reset)
		return
	}
	fmt.Printf("%sInvalid download index: %s%s\n", Red, target, Reset)
}

// ========== RQBIT STREAMING ENGINE (ZERO-DISK) ==========

func startRqbitServer(cacheDir string) (*exec.Cmd, error) {
	if _, err := exec.LookPath("rqbit"); err != nil {
		return nil, fmt.Errorf("'rqbit' streaming engine is not installed. Run: pkg install rqbit")
	}

	_ = exec.Command("pkill", "-9", "rqbit").Run()
	time.Sleep(150 * time.Millisecond)

	cmd := exec.Command("rqbit",
		"--http-api-listen-addr", fmt.Sprintf("0.0.0.0:%d", StreamPort),
		"server", "start", cacheDir,
		"--disable-persistence",
	)
	cmd.Stdout = nil
	cmd.Stderr = nil

	if err := cmd.Start(); err != nil {
		return nil, err
	}

	client := &http.Client{Timeout: 300 * time.Millisecond}
	testURL := fmt.Sprintf("http://127.0.0.1:%d/", StreamPort)
	for i := 0; i < 35; i++ {
		time.Sleep(80 * time.Millisecond)
		resp, err := client.Get(testURL)
		if err == nil && resp.StatusCode == 200 {
			_ = resp.Body.Close()
			return cmd, nil
		}
		if resp != nil {
			_ = resp.Body.Close()
		}
	}

	return cmd, nil
}

func pauseRqbitTorrent(torrentID int) {
	client := &http.Client{Timeout: 2 * time.Second}
	req, _ := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/torrents/%d/pause", StreamPort, torrentID), nil)
	if resp, err := client.Do(req); err == nil && resp != nil {
		_ = resp.Body.Close()
	}
}

func resumeRqbitTorrent(torrentID int) {
	client := &http.Client{Timeout: 2 * time.Second}
	req, _ := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/torrents/%d/start", StreamPort, torrentID), nil)
	if resp, err := client.Do(req); err == nil && resp != nil {
		_ = resp.Body.Close()
	}
}

func setRqbitOnlyFile(torrentID, fileIdx int) {
	body := fmt.Sprintf(`{"only_files": [%d]}`, fileIdx)
	client := &http.Client{Timeout: 2 * time.Second}
	req, err := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/torrents/%d/update_only_files", StreamPort, torrentID), strings.NewReader(body))
	if err == nil {
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err == nil && resp != nil {
			_ = resp.Body.Close()
		}
	}
}

func deleteRqbitTorrent(torrentID int) {
	client := &http.Client{Timeout: 2 * time.Second}
	req, err := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/torrents/%d/delete", StreamPort, torrentID), nil)
	if err == nil {
		resp, err := client.Do(req)
		if err == nil && resp != nil {
			_ = resp.Body.Close()
		}
	}
}

func startStreamGateway(torrentID, fileIdx int, cleanFileName string) *http.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/stream/"+cleanFileName, func(w http.ResponseWriter, r *http.Request) {
		backendURL := fmt.Sprintf("http://127.0.0.1:%d/torrents/%d/stream/%d", StreamPort, torrentID, fileIdx)
		req, err := http.NewRequestWithContext(r.Context(), r.Method, backendURL, nil)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		for k, v := range r.Header {
			req.Header[k] = v
		}

		client := &http.Client{Timeout: 0}
		resp, err := client.Do(req)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()

		ext := strings.ToLower(filepath.Ext(cleanFileName))
		switch ext {
		case ".mp4":
			w.Header().Set("Content-Type", "video/mp4")
		case ".mkv":
			w.Header().Set("Content-Type", "video/x-matroska")
		case ".webm":
			w.Header().Set("Content-Type", "video/webm")
		default:
			w.Header().Set("Content-Type", "video/mp4")
		}
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename=%q", cleanFileName))

		for k, v := range resp.Header {
			if strings.EqualFold(k, "Content-Type") {
				continue
			}
			w.Header()[k] = v
		}

		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	})

	server := &http.Server{
		Addr:    fmt.Sprintf("0.0.0.0:%d", StreamGatewayPort),
		Handler: mux,
	}

	go func() {
		_ = server.ListenAndServe()
	}()

	return server
}

// ========== TOKYO NIGHT THEME & STYLES ==========

var (
	tokyoBg          = lipgloss.Color("#1a1b26")
	tokyoBgDark      = lipgloss.Color("#16161e")
	tokyoBgHighlight = lipgloss.Color("#24283b")
	tokyoBorder      = lipgloss.Color("#3b4261")
	tokyoFg          = lipgloss.Color("#c0caf5")
	tokyoFgDim       = lipgloss.Color("#565f89")
	tokyoCyan        = lipgloss.Color("#7dcfff")
	tokyoGreen       = lipgloss.Color("#9ece6a")
	tokyoYellow      = lipgloss.Color("#e0af68")
	tokyoRed         = lipgloss.Color("#f7768e")
	tokyoMagenta     = lipgloss.Color("#bb9af7")

	styleTabActive = lipgloss.NewStyle().
			Background(lipgloss.Color("#33467C")).
			Foreground(lipgloss.Color("#ffffff")).
			Bold(true).
			Padding(0, 2)

	styleTabInactive = lipgloss.NewStyle().
				Background(tokyoBgDark).
				Foreground(tokyoFgDim).
				Padding(0, 2)

	styleHeader = lipgloss.NewStyle().
			Background(tokyoBgDark).
			Border(lipgloss.NormalBorder(), false, false, true, false).
			BorderForeground(tokyoBorder)

	stylePane = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(tokyoBorder).
			Padding(0, 1)

	stylePaneFocused = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(tokyoCyan).
				Padding(0, 1)

	styleBadgeSource = lipgloss.NewStyle().
				Background(tokyoBgHighlight).Foreground(tokyoMagenta).
				Padding(0, 1).Bold(true)

	styleBadgeSeedersHigh = lipgloss.NewStyle().Foreground(tokyoGreen).Bold(true)
	styleBadgeSeedersMid  = lipgloss.NewStyle().Foreground(tokyoYellow).Bold(true)
	styleBadgeSeedersLow  = lipgloss.NewStyle().Foreground(tokyoRed).Bold(true)

	styleStatusBar = lipgloss.NewStyle().
			Background(tokyoBgDark).Foreground(tokyoFgDim).Padding(0, 1)

	styleTitle    = lipgloss.NewStyle().Bold(true).Foreground(tokyoFg)
	styleDim      = lipgloss.NewStyle().Foreground(tokyoFgDim)
	styleAccent   = lipgloss.NewStyle().Foreground(tokyoCyan).Bold(true)
	styleGreen    = lipgloss.NewStyle().Foreground(tokyoGreen)
	styleYellow   = lipgloss.NewStyle().Foreground(tokyoYellow)
	styleRed      = lipgloss.NewStyle().Foreground(tokyoRed)
)

func getHealthBadge(seeders int) (string, lipgloss.Style) {
	switch {
	case seeders >= 100:
		return "🟢 Ultra Healthy", styleBadgeSeedersHigh
	case seeders >= 30:
		return "🟢 Healthy", styleBadgeSeedersHigh
	case seeders >= 8:
		return "🟡 Medium", styleBadgeSeedersMid
	case seeders > 0:
		return "🟠 Low Seeds", styleBadgeSeedersLow
	default:
		return "🔴 No Seeds", lipgloss.NewStyle().Foreground(tokyoRed)
	}
}

func getCodecBadge(codec string) string {
	c := strings.ToLower(codec)
	switch {
	case strings.Contains(c, "hevc"), strings.Contains(c, "x265"):
		return "HEVC x265"
	case strings.Contains(c, "avc"), strings.Contains(c, "x264"):
		return "AVC x264"
	case strings.Contains(c, "av1"):
		return "AV1"
	default:
		return codec
	}
}

func renderProgressBar(percent float64, width int, color lipgloss.Color) string {
	if width < 6 {
		width = 6
	}
	filled := int(math.Round(percent / 100 * float64(width)))
	if filled > width {
		filled = width
	}
	empty := width - filled
	barStyle := lipgloss.NewStyle().Foreground(color)
	emptyStyle := lipgloss.NewStyle().Foreground(tokyoBorder)
	filledPart := barStyle.Render(strings.Repeat("█", filled))
	emptyPart := emptyStyle.Render(strings.Repeat("░", empty))
	return fmt.Sprintf("%s%s", filledPart, emptyPart)
}

// ========== BUBBLE TEA ARCHITECTURE ==========

type tabID int

const (
	TabSearch tabID = iota
	TabDownloads
	TabStream
	TabSettings
)

type StreamLifecycleState int

const (
	StreamStateIdle StreamLifecycleState = iota
	StreamStateConnecting
	StreamStateSelectingEpisode
	StreamStateBuffering
	StreamStatePlaying
	StreamStateError
)

type searchFinishedMsg []TorrentItem
type tasksUpdateMsg []AriaTask

type streamConnectingStatusMsg string
type streamFilesResolvedMsg struct {
	item      TorrentItem
	torrentID int
	files     []StreamVideoFile
	cacheDir  string
	rqCmd     *exec.Cmd
}
type streamLiveReadyMsg struct {
	item       TorrentItem
	torrentID  int
	fileIdx    int
	fileName   string
	cleanName  string
	fileSize   int64
	codec      string
	streamURL  string
	lanURL     string
	cacheDir   string
	rqCmd      *exec.Cmd
	gateway    *http.Server
}
type streamStatsTickMsg *RqbitStreamStats
type streamErrMsg string

type model struct {
	width, height int
	activeTab     tabID
	tabs          []string

	// Tab 1: Search
	searchInput  textinput.Model
	spinner      spinner.Model
	results      []TorrentItem
	filtered     []TorrentItem
	cursor       int
	scrollOffset int
	searchFilter string
	tierIdx      int
	sourceIdx    int
	loading      bool
	initialQuery string
	sourceFlag   string
	qualityFlag  string

	// Tab 2: Downloads
	tasks    []AriaTask
	dlCursor int

	// Tab 3: Stream Engine
	streamState     StreamLifecycleState
	streamStatusMsg string
	streamItem      TorrentItem
	streamTorrentID int
	streamFiles     []StreamVideoFile
	streamFileCur   int
	streamChosen    StreamVideoFile
	streamCleanName string
	streamURL       string
	streamLanURL    string
	streamCodec     string
	streamCacheDir  string
	streamCmd       *exec.Cmd
	streamGateway   *http.Server
	streamStats     *RqbitStreamStats
	streamError     string
	streamPlayerRan bool
	streamPaused    bool

	// Tab 4: Settings
	config TorqConfig

	// UI Overlays
	showFilterInput bool
	filterInput     textinput.Model
	statusMsg       string
	statusExpiry    time.Time
}

func initialModel(query, sourceFlag, qualityFlag string, startTab tabID) model {
	ti := textinput.New()
	ti.Placeholder = "Search anime, movies, series... (e.g. Frieren 1080p)"
	if query == "" && startTab == TabSearch {
		ti.Focus()
	} else {
		ti.Blur()
	}
	ti.CharLimit = 200
	ti.Width = 50
	ti.PromptStyle = lipgloss.NewStyle().Foreground(tokyoCyan)
	ti.TextStyle = lipgloss.NewStyle().Foreground(tokyoFg)
	if query != "" {
		ti.SetValue(query)
	}

	fi := textinput.New()
	fi.Placeholder = "filter results..."
	fi.CharLimit = 100
	fi.Width = 30

	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = lipgloss.NewStyle().Foreground(tokyoCyan)

	m := model{
		activeTab:    startTab,
		tabs:         []string{"1: Search & Discover", "2: Active Downloads", "3: Stream Dashboard", "4: Settings"},
		searchInput:  ti,
		filterInput:  fi,
		spinner:      sp,
		initialQuery: query,
		sourceFlag:   sourceFlag,
		qualityFlag:  qualityFlag,
		tierIdx:      0,
		sourceIdx:    0,
		config:       loadTorqConfig(),
		streamState:  StreamStateIdle,
	}
	if query != "" && startTab == TabSearch {
		m.loading = true
	}
	return m
}

func (m model) Init() tea.Cmd {
	cmds := []tea.Cmd{tea.EnterAltScreen, m.spinner.Tick, textinput.Blink}
	if m.initialQuery != "" && m.activeTab == TabSearch {
		cmds = append(cmds, func() tea.Msg {
			res := performSearch(m.initialQuery, m.sourceFlag)
			return searchFinishedMsg(res)
		})
	}
	cmds = append(cmds, m.pollTasks())
	return tea.Batch(cmds...)
}

func (m model) pollTasks() tea.Cmd {
	return tea.Tick(800*time.Millisecond, func(t time.Time) tea.Msg {
		return tasksUpdateMsg(getActiveTasks())
	})
}

func (m model) pollStreamStats() tea.Cmd {
	if m.streamState != StreamStateBuffering && m.streamState != StreamStatePlaying {
		return nil
	}
	torrentID := m.streamTorrentID
	return tea.Tick(600*time.Millisecond, func(t time.Time) tea.Msg {
		client := &http.Client{Timeout: 1 * time.Second}
		statsURL := fmt.Sprintf("http://127.0.0.1:%d/torrents/%d/stats/v1", StreamPort, torrentID)
		resp, err := client.Get(statsURL)
		if err != nil {
			return streamStatsTickMsg(nil)
		}
		defer resp.Body.Close()
		var stats RqbitStreamStats
		if err := json.NewDecoder(resp.Body).Decode(&stats); err == nil {
			return streamStatsTickMsg(&stats)
		}
		return streamStatsTickMsg(nil)
	})
}

func (m *model) applyFilters() {
	tierFilters := append([]string{"ALL"}, qualityOrder...)
	sourceFilters := []string{"ALL", "ThePirateBay", "YTS", "Nyaa", "AnimeTosho"}

	targetTier := tierFilters[m.tierIdx]
	targetSource := sourceFilters[m.sourceIdx]

	var filtered []TorrentItem
	for _, it := range m.results {
		if targetTier != "ALL" && it.Tier != targetTier {
			continue
		}
		if targetSource != "ALL" && it.Source != targetSource {
			continue
		}
		if m.searchFilter != "" && !strings.Contains(strings.ToLower(it.Title), strings.ToLower(m.searchFilter)) {
			continue
		}
		filtered = append(filtered, it)
	}
	sort.Slice(filtered, func(i, j int) bool {
		return filtered[i].Seeders > filtered[j].Seeders
	})
	m.filtered = filtered
	m.cursor = 0
	m.scrollOffset = 0
}

func (m *model) cleanupStream() {
	if m.streamGateway != nil {
		_ = m.streamGateway.Close()
		m.streamGateway = nil
	}
	if m.streamTorrentID > 0 {
		deleteRqbitTorrent(m.streamTorrentID)
	}
	if m.streamCmd != nil && m.streamCmd.Process != nil {
		_ = m.streamCmd.Process.Kill()
		_ = m.streamCmd.Wait()
		m.streamCmd = nil
	}
	_ = exec.Command("pkill", "-9", "rqbit").Run()
	if m.streamCacheDir != "" {
		_ = os.RemoveAll(m.streamCacheDir)
		m.streamCacheDir = ""
	}
	m.streamState = StreamStateIdle
	m.streamStatusMsg = ""
	m.streamStats = nil
	m.streamPlayerRan = false
	m.streamPaused = false
}

func startStreamCmd(item TorrentItem) tea.Cmd {
	return func() tea.Msg {
		if _, err := exec.LookPath("rqbit"); err != nil {
			return streamErrMsg("rqbit streaming engine is not installed. Run: pkg install rqbit")
		}

		cacheDir, err := os.MkdirTemp("", "torq-stream-*")
		if err != nil {
			cacheDir = filepath.Join(os.TempDir(), fmt.Sprintf("torq-stream-%d", time.Now().UnixNano()))
			_ = os.MkdirAll(cacheDir, 0700)
		}

		rqCmd, err := startRqbitServer(cacheDir)
		if err != nil {
			_ = os.RemoveAll(cacheDir)
			return streamErrMsg(fmt.Sprintf("Failed starting rqbit: %v", err))
		}

		// Add torrent to rqbit
		addURL := fmt.Sprintf("http://127.0.0.1:%d/torrents", StreamPort)
		client := &http.Client{Timeout: 90 * time.Second}
		req, err := http.NewRequest("POST", addURL, strings.NewReader(item.Magnet))
		if err != nil {
			_ = rqCmd.Process.Kill()
			_ = os.RemoveAll(cacheDir)
			return streamErrMsg(fmt.Sprintf("Failed adding torrent: %v", err))
		}
		req.Header.Set("Content-Type", "text/plain")

		resp, err := client.Do(req)
		if err != nil {
			_ = rqCmd.Process.Kill()
			_ = os.RemoveAll(cacheDir)
			return streamErrMsg(fmt.Sprintf("Swarm metadata timeout: %v", err))
		}
		defer resp.Body.Close()

		var addResp struct {
			ID      int `json:"id"`
			Details struct {
				Files []struct {
					Name   string `json:"name"`
					Length int64  `json:"length"`
				} `json:"files"`
			} `json:"details"`
			Files []struct {
				Name   string `json:"name"`
				Length int64  `json:"length"`
			} `json:"files"`
		}
		bodyBytes, _ := io.ReadAll(resp.Body)
		_ = json.Unmarshal(bodyBytes, &addResp)

		torrentID := addResp.ID
		pauseRqbitTorrent(torrentID)

		rawFiles := addResp.Details.Files
		if len(rawFiles) == 0 {
			rawFiles = addResp.Files
		}

		// If files not yet populated, poll for metadata
		if len(rawFiles) == 0 {
			pollClient := &http.Client{Timeout: 2 * time.Second}
			startWait := time.Now()
			for time.Since(startWait) < 30*time.Second {
				time.Sleep(1 * time.Second)
				getResp, err := pollClient.Get(fmt.Sprintf("http://127.0.0.1:%d/torrents/%d", StreamPort, torrentID))
				if err == nil && getResp.StatusCode == 200 {
					var detailResp struct {
						Files []struct {
							Name   string `json:"name"`
							Length int64  `json:"length"`
						} `json:"files"`
						Details struct {
							Files []struct {
								Name   string `json:"name"`
								Length int64  `json:"length"`
							} `json:"files"`
						} `json:"details"`
					}
					_ = json.NewDecoder(getResp.Body).Decode(&detailResp)
					getResp.Body.Close()
					fList := detailResp.Files
					if len(fList) == 0 {
						fList = detailResp.Details.Files
					}
					if len(fList) > 0 {
						rawFiles = fList
						break
					}
				} else if getResp != nil {
					getResp.Body.Close()
				}
			}
		}

		if len(rawFiles) == 0 {
			deleteRqbitTorrent(torrentID)
			_ = rqCmd.Process.Kill()
			_ = os.RemoveAll(cacheDir)
			return streamErrMsg("Swarm metadata resolution timed out (could not read file list).")
		}

		// Filter video candidates
		var candidates []StreamVideoFile
		for idx, f := range rawFiles {
			ext := strings.ToLower(filepath.Ext(f.Name))
			if videoExts[ext] {
				candidates = append(candidates, StreamVideoFile{Index: idx, Name: f.Name, Length: f.Length})
			}
		}
		if len(candidates) == 0 {
			for idx, f := range rawFiles {
				candidates = append(candidates, StreamVideoFile{Index: idx, Name: f.Name, Length: f.Length})
			}
		}
		sort.Slice(candidates, func(i, j int) bool {
			return candidates[i].Name < candidates[j].Name
		})

		return streamFilesResolvedMsg{
			item:      item,
			torrentID: torrentID,
			files:     candidates,
			cacheDir:  cacheDir,
			rqCmd:     rqCmd,
		}
	}
}

func launchStreamFileCmd(item TorrentItem, torrentID int, chosen StreamVideoFile, cacheDir string, rqCmd *exec.Cmd) tea.Cmd {
	return func() tea.Msg {
		setRqbitOnlyFile(torrentID, chosen.Index)
		resumeRqbitTorrent(torrentID)

		cleanName := cleanURLFileName(chosen.Name)
		gateway := startStreamGateway(torrentID, chosen.Index, cleanName)

		streamURL := fmt.Sprintf("http://127.0.0.1:%d/stream/%s", StreamGatewayPort, cleanName)
		lanIP := getOutboundIP()
		lanURL := ""
		if lanIP != "" {
			lanURL = fmt.Sprintf("http://%s:%d/stream/%s", lanIP, StreamGatewayPort, cleanName)
		}

		go copyToClipboard(streamURL)
		sendNotification("Torq Stream Ready", chosen.Name)

		codec := detectCodec(item.Title + " " + chosen.Name)

		return streamLiveReadyMsg{
			item:       item,
			torrentID:  torrentID,
			fileIdx:    chosen.Index,
			fileName:   chosen.Name,
			cleanName:  cleanName,
			fileSize:   chosen.Length,
			codec:      codec,
			streamURL:  streamURL,
			lanURL:     lanURL,
			cacheDir:   cacheDir,
			rqCmd:      rqCmd,
			gateway:    gateway,
		}
	}
}

// ========== UPDATE & EVENT HANDLER ==========

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.searchInput.Width = max(20, m.width-60)
		return m, nil

	case tea.KeyMsg:
		// Universal Tab & Shift+Tab navigation (always active)
		if msg.Type == tea.KeyTab || msg.String() == "tab" || msg.String() == "\t" {
			m.searchInput.Blur()
			m.showFilterInput = false
			m.filterInput.Blur()
			m.activeTab = (m.activeTab + 1) % 4
			return m, nil
		}
		if msg.Type == tea.KeyShiftTab || msg.String() == "shift+tab" || msg.String() == "backtab" {
			m.searchInput.Blur()
			m.showFilterInput = false
			m.filterInput.Blur()
			m.activeTab--
			if m.activeTab < 0 {
				m.activeTab = 3
			}
			return m, nil
		}

		// Global keys
		switch msg.String() {
		case "ctrl+c":
			m.cleanupStream()
			return m, tea.Quit

		case "q":
			if m.showFilterInput {
				m.showFilterInput = false
				m.filterInput.Blur()
				m.searchInput.Focus()
				return m, nil
			}
			// If inside TabSearch input, ignore 'q' as quit
			if m.activeTab == TabSearch && m.searchInput.Focused() {
				break
			}
			if m.activeTab == TabStream && (m.streamState == StreamStateBuffering || m.streamState == StreamStatePlaying) {
				m.cleanupStream()
				m.statusMsg = "Stream stopped and temporary cache purged."
				m.statusExpiry = time.Now().Add(3 * time.Second)
				return m, nil
			}
			m.cleanupStream()
			return m, tea.Quit

		case "1", "2", "3", "4":
			if !m.searchInput.Focused() && !m.showFilterInput {
				n, _ := strconv.Atoi(msg.String())
				m.activeTab = tabID(n - 1)
				return m, nil
			}
		}

		// Tab-specific keybindings
		switch m.activeTab {
		case TabSearch:
			if m.showFilterInput {
				switch msg.String() {
				case "enter":
					m.searchFilter = m.filterInput.Value()
					m.showFilterInput = false
					m.filterInput.Blur()
					m.applyFilters()
					return m, nil
				case "esc":
					m.showFilterInput = false
					m.filterInput.Blur()
					return m, nil
				default:
					var cmd tea.Cmd
					m.filterInput, cmd = m.filterInput.Update(msg)
					cmds = append(cmds, cmd)
					return m, tea.Batch(cmds...)
				}
			}

			if m.searchInput.Focused() {
				switch msg.String() {
				case "enter":
					q := strings.TrimSpace(m.searchInput.Value())
					if q != "" {
						m.loading = true
						m.results = nil
						m.filtered = nil
						m.cursor = 0
						return m, func() tea.Msg {
							res := performSearch(q, m.sourceFlag)
							return searchFinishedMsg(res)
						}
					}
					return m, nil
				case "esc":
					m.searchInput.Blur()
					return m, nil
				case "down":
					if len(m.filtered) > 0 {
						m.searchInput.Blur()
						m.cursor = 0
						return m, nil
					}
				default:
					var cmd tea.Cmd
					m.searchInput, cmd = m.searchInput.Update(msg)
					cmds = append(cmds, cmd)
					return m, tea.Batch(cmds...)
				}
			}

			switch msg.String() {
			case "up", "k":
				if m.cursor > 0 {
					m.cursor--
					if m.cursor < m.scrollOffset {
						m.scrollOffset = m.cursor
					}
				}
			case "down", "j":
				if m.cursor < len(m.filtered)-1 {
					m.cursor++
					itemsPerPage := getItemsPerPage(m.height, m.showFilterInput)
					if m.cursor >= m.scrollOffset+itemsPerPage {
						m.scrollOffset = m.cursor - itemsPerPage + 1
					}
				}
			case "pgdown", "pagedown", "page_down", "right":
				itemsPerPage := getItemsPerPage(m.height, m.showFilterInput)
				m.cursor += itemsPerPage
				if m.cursor >= len(m.filtered) {
					m.cursor = len(m.filtered) - 1
				}
				if m.cursor >= m.scrollOffset+itemsPerPage {
					m.scrollOffset = m.cursor - itemsPerPage + 1
				}
			case "pgup", "pageup", "page_up", "left":
				itemsPerPage := getItemsPerPage(m.height, m.showFilterInput)
				m.cursor -= itemsPerPage
				if m.cursor < 0 {
					m.cursor = 0
				}
				if m.cursor < m.scrollOffset {
					m.scrollOffset = m.cursor
				}
			case "home":
				m.cursor = 0
				m.scrollOffset = 0
			case "end":
				if len(m.filtered) > 0 {
					m.cursor = len(m.filtered) - 1
					itemsPerPage := getItemsPerPage(m.height, m.showFilterInput)
					if m.cursor >= itemsPerPage {
						m.scrollOffset = m.cursor - itemsPerPage + 1
					}
				}
			case "/":
				m.showFilterInput = true
				m.filterInput.Focus()
				m.searchInput.Blur()
				return m, textinput.Blink
			case "i", "I":
				m.searchInput.Focus()
				return m, textinput.Blink
			case "t":
				m.tierIdx = (m.tierIdx + 1) % (len(qualityOrder) + 1)
				m.applyFilters()
			case "s":
				m.sourceIdx = (m.sourceIdx + 1) % 5
				m.applyFilters()
			case "enter", "d":
				if len(m.filtered) > 0 {
					item := m.filtered[m.cursor]
					dest := getDownloadsDir()
					hasSpace, freeB := checkDiskSpace(dest, item.RawSize)
					if !hasSpace {
						m.statusMsg = fmt.Sprintf("⚠️ Low disk space! Need %s, only %s free.", item.Size, formatBytes(freeB))
						m.statusExpiry = time.Now().Add(4 * time.Second)
						return m, nil
					}
					ensureAriaDaemon(dest)
					_, err := addMagnet(item.Magnet, dest)
					if err == nil {
						sendNotification("Torq Download Started", item.Title)
						m.statusMsg = fmt.Sprintf("✔ Queued: %s", truncate(item.Title, 40))
						m.statusExpiry = time.Now().Add(3 * time.Second)
						m.activeTab = TabDownloads
					} else {
						m.statusMsg = fmt.Sprintf("✖ Failed: %v", err)
						m.statusExpiry = time.Now().Add(3 * time.Second)
					}
				}
			case "p":
				if len(m.filtered) > 0 {
					item := m.filtered[m.cursor]
					m.cleanupStream()
					m.streamState = StreamStateConnecting
					m.streamItem = item
					m.streamStatusMsg = "Initializing rqbit & discovering tracker swarm..."
					m.activeTab = TabStream
					return m, startStreamCmd(item)
				}
			case "c", "m":
				if len(m.filtered) > 0 {
					item := m.filtered[m.cursor]
					if copyToClipboard(item.Magnet) {
						m.statusMsg = "✔ Magnet copied to clipboard!"
					} else {
						m.statusMsg = fmt.Sprintf("Magnet: %s...", truncate(item.Magnet, 35))
					}
					m.statusExpiry = time.Now().Add(3 * time.Second)
				}
			}

		case TabDownloads:
			switch msg.String() {
			case "up", "k":
				if m.dlCursor > 0 {
					m.dlCursor--
				}
			case "down", "j":
				if m.dlCursor < len(m.tasks)-1 {
					m.dlCursor++
				}
			case "x", "c":
				if len(m.tasks) > 0 && m.dlCursor < len(m.tasks) {
					gid := m.tasks[m.dlCursor].GID
					_, _ = ariaRPC("aria2.remove", []interface{}{gid})
					_, _ = ariaRPC("aria2.purgeDownloadResult", nil)
					m.statusMsg = "Download cancelled."
					m.statusExpiry = time.Now().Add(2 * time.Second)
				}
			case "p", " ":
				if len(m.tasks) > 0 && m.dlCursor < len(m.tasks) {
					t := m.tasks[m.dlCursor]
					if t.Status == "paused" {
						_, _ = ariaRPC("aria2.unpause", []interface{}{t.GID})
						m.statusMsg = "Download resumed."
					} else {
						_, _ = ariaRPC("aria2.pause", []interface{}{t.GID})
						m.statusMsg = "Download paused."
					}
					m.statusExpiry = time.Now().Add(2 * time.Second)
				}
			case "o":
				openPath(getDownloadsDir())
				m.statusMsg = "Opening download directory..."
				m.statusExpiry = time.Now().Add(2 * time.Second)
			}

		case TabStream:
			switch m.streamState {
			case StreamStateSelectingEpisode:
				switch msg.String() {
				case "up", "k":
					if m.streamFileCur > 0 {
						m.streamFileCur--
					}
				case "down", "j":
					if m.streamFileCur < len(m.streamFiles)-1 {
						m.streamFileCur++
					}
				case "enter":
					chosen := m.streamFiles[m.streamFileCur]
					m.streamChosen = chosen
					m.streamState = StreamStateBuffering
					m.streamStatusMsg = fmt.Sprintf("Selected: %s. Setting up stream gateway...", chosen.Name)
					return m, launchStreamFileCmd(m.streamItem, m.streamTorrentID, chosen, m.streamCacheDir, m.streamCmd)
				case "esc", "x":
					m.cleanupStream()
					m.statusMsg = "Stream selection cancelled."
					m.statusExpiry = time.Now().Add(2 * time.Second)
				}
			case StreamStateBuffering, StreamStatePlaying:
				switch msg.String() {
				case "o":
					if m.streamURL != "" {
						openVideoPlayer(m.streamURL)
						m.statusMsg = "Re-sent player intent for Rex Player / Video Player."
						m.statusExpiry = time.Now().Add(3 * time.Second)
					}
				case "c":
					if m.streamURL != "" {
						if copyToClipboard(m.streamURL) {
							m.statusMsg = "✔ Stream URL copied to clipboard!"
						} else {
							m.statusMsg = fmt.Sprintf("URL: %s", m.streamURL)
						}
						m.statusExpiry = time.Now().Add(3 * time.Second)
					}
				case "p", " ":
					if m.streamPaused {
						resumeRqbitTorrent(m.streamTorrentID)
						m.streamPaused = false
						m.statusMsg = "Stream resumed."
					} else {
						pauseRqbitTorrent(m.streamTorrentID)
						m.streamPaused = true
						m.statusMsg = "Stream paused."
					}
					m.statusExpiry = time.Now().Add(2 * time.Second)
				case "x":
					m.cleanupStream()
					m.statusMsg = "Stream stopped and temporary cache purged."
					m.statusExpiry = time.Now().Add(3 * time.Second)
				}
			}

		case TabSettings:
			switch msg.String() {
			case "l":
				if m.config.MaxDownloadLimit == "0" {
					m.config.MaxDownloadLimit = "2M"
				} else {
					m.config.MaxDownloadLimit = "0"
				}
				_ = saveTorqConfig(m.config)
				ensureAriaDaemon(getDownloadsDir())
				m.statusMsg = fmt.Sprintf("Download cap toggled: %s", m.config.MaxDownloadLimit)
				m.statusExpiry = time.Now().Add(2 * time.Second)
			}
		}

	case searchFinishedMsg:
		m.loading = false
		m.results = []TorrentItem(msg)
		for i := range m.results {
			if m.results[i].Codec == "" {
				m.results[i].Codec = detectCodec(m.results[i].Title)
			}
		}
		m.applyFilters()
		m.searchInput.Blur()
		if len(m.results) == 0 {
			m.statusMsg = "No results found"
			m.statusExpiry = time.Now().Add(3 * time.Second)
		}
		return m, nil

	case tasksUpdateMsg:
		m.tasks = []AriaTask(msg)
		if m.dlCursor >= len(m.tasks) {
			m.dlCursor = len(m.tasks) - 1
		}
		if m.dlCursor < 0 {
			m.dlCursor = 0
		}
		cmds = append(cmds, m.pollTasks())
		return m, tea.Batch(cmds...)

	case streamConnectingStatusMsg:
		m.streamStatusMsg = string(msg)
		return m, nil

	case streamFilesResolvedMsg:
		m.streamItem = msg.item
		m.streamTorrentID = msg.torrentID
		m.streamFiles = msg.files
		m.streamCacheDir = msg.cacheDir
		m.streamCmd = msg.rqCmd

		if len(msg.files) == 1 {
			chosen := msg.files[0]
			m.streamChosen = chosen
			m.streamState = StreamStateBuffering
			m.streamStatusMsg = "Single video file isolated. Starting video gateway..."
			return m, launchStreamFileCmd(msg.item, msg.torrentID, chosen, msg.cacheDir, msg.rqCmd)
		}

		m.streamState = StreamStateSelectingEpisode
		m.streamFileCur = 0
		m.streamStatusMsg = fmt.Sprintf("Multi-file release (%d videos). Choose an episode:", len(msg.files))
		return m, nil

	case streamLiveReadyMsg:
		m.streamItem = msg.item
		m.streamTorrentID = msg.torrentID
		m.streamChosen = StreamVideoFile{Index: msg.fileIdx, Name: msg.fileName, Length: msg.fileSize}
		m.streamCleanName = msg.cleanName
		m.streamCodec = msg.codec
		m.streamURL = msg.streamURL
		m.streamLanURL = msg.lanURL
		m.streamCacheDir = msg.cacheDir
		m.streamCmd = msg.rqCmd
		m.streamGateway = msg.gateway
		m.streamState = StreamStateBuffering
		m.streamPlayerRan = false

		openVideoPlayer(msg.streamURL)
		m.streamPlayerRan = true
		m.streamState = StreamStatePlaying
		m.statusMsg = "Player launched! Streaming live directly from tracker swarm."
		m.statusExpiry = time.Now().Add(4 * time.Second)

		return m, m.pollStreamStats()

	case streamStatsTickMsg:
		if msg != nil {
			m.streamStats = msg
		}
		if m.streamState == StreamStateBuffering || m.streamState == StreamStatePlaying {
			return m, m.pollStreamStats()
		}
		return m, nil

	case streamErrMsg:
		m.streamState = StreamStateError
		m.streamError = string(msg)
		m.cleanupStream()
		return m, nil

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		cmds = append(cmds, cmd)
		return m, tea.Batch(cmds...)
	}

	return m, tea.Batch(cmds...)
}

// ========== VIEWS & RENDERING ==========

func (m model) View() string {
	if m.width == 0 {
		return "Loading torq TUI..."
	}

	// 1. Navigation Header
	var tabs []string
	for i, t := range m.tabs {
		if tabID(i) == m.activeTab {
			tabs = append(tabs, styleTabActive.Render(t))
		} else {
			tabs = append(tabs, styleTabInactive.Render(t))
		}
	}
	header := lipgloss.JoinHorizontal(lipgloss.Top, tabs...)
	header = styleHeader.Width(m.width).Render(header + strings.Repeat(" ", max(0, m.width-lipgloss.Width(header)-2)))

	// 2. Status Bar
	statusBar := m.renderStatusBar()

	// 3. Tab Body
	var content string
	switch m.activeTab {
	case TabSearch:
		content = m.viewSearch()
	case TabDownloads:
		content = m.viewDownloads()
	case TabStream:
		content = m.viewStream()
	case TabSettings:
		content = m.viewSettings()
	}

	headerH := lipgloss.Height(header)
	statusH := lipgloss.Height(statusBar)
	mainHeight := m.height - headerH - statusH
	if mainHeight < 5 {
		mainHeight = 5
	}
	// Defensive line-clamp to ensure content matches mainHeight exactly
	cLines := strings.Split(content, "\n")
	if len(cLines) > mainHeight {
		content = strings.Join(cLines[:mainHeight], "\n")
	} else if len(cLines) < mainHeight {
		content = content + strings.Repeat("\n", mainHeight-len(cLines))
	}

	fullView := lipgloss.JoinVertical(lipgloss.Left, header, content, statusBar)
	vLines := strings.Split(fullView, "\n")
	if len(vLines) > m.height {
		return strings.Join(vLines[:m.height], "\n")
	}
	return fullView
}

func (m model) renderStatusBar() string {
	var hints string
	switch m.activeTab {
	case TabSearch:
		if m.searchInput.Focused() {
			hints = "[Enter] Search  [Esc] Unfocus  [Tab] Switch Tab  [Ctrl+C] Quit"
		} else if m.showFilterInput {
			hints = "[Enter] Apply Filter  [Esc] Cancel"
		} else {
			hints = "[▲/▼] Move │ [PgUp/Dn] Page │ [Enter] DL │ [p] Stream │ [/] Filter │ [t] Tier │ [s] Src │ [c] Mag │ [i] Search │ [Tab] Switch"
		}
	case TabDownloads:
		hints = "[▲/▼] Navigate │ [p/Space] Pause/Resume │ [c/x] Cancel │ [o] Open Dir │ [Tab] Switch Tab"
	case TabStream:
		if m.streamState == StreamStateSelectingEpisode {
			hints = "[▲/▼] Select Episode │ [Enter] Stream Video │ [x] Cancel"
		} else if m.streamState == StreamStateBuffering || m.streamState == StreamStatePlaying {
			hints = "[o] Re-open Player Intent │ [c] Copy Stream URL │ [p/Space] Pause/Resume │ [x/q] Stop Stream & Clean │ [Tab] Switch Tab"
		} else {
			hints = "[1] Go to Search & press [p] on any torrent to stream │ [Tab] Switch Tab"
		}
	case TabSettings:
		hints = "[l] Toggle 2M Cap │ torq limit <speed> │ [Tab] Switch Tab │ [q] Quit"
	}

	if m.statusMsg != "" && time.Now().Before(m.statusExpiry) {
		hints = styleGreen.Render(m.statusMsg) + " │ " + hints
	}
	return styleStatusBar.Width(m.width).Render(hints)
}

func (m model) viewSearch() string {
	// Search bar row
	var searchRow string
	if m.searchInput.Focused() {
		searchRow = lipgloss.JoinHorizontal(lipgloss.Center,
			styleAccent.Render("  "),
			m.searchInput.View(),
		)
	} else {
		q := m.searchInput.Value()
		if q == "" {
			q = "Press [i] to search"
		}
		searchRow = styleDim.Render(fmt.Sprintf("  Search: %s", q))
	}

	// Filter bar row
	tierFilters := append([]string{"ALL"}, qualityOrder...)
	sourceFilters := []string{"ALL", "TPB", "YTS", "Nyaa", "Tosho"}
	tierLabel := tierFilters[m.tierIdx]
	srcLabel := sourceFilters[m.sourceIdx]

	dispTier := "ALL"
	if tierLabel != "ALL" {
		dispTier = qualityShort[tierLabel]
	}

	topH := 2
	if m.showFilterInput {
		topH = 3
	}

	mainHeight := m.height - 3
	paneHeight := mainHeight - topH
	if paneHeight < 8 {
		paneHeight = 8
	}
	usableLines := paneHeight - 2

	itemsPerPage := max(3, (usableLines-1)/2)
	totalPages := 1
	if len(m.filtered) > 0 {
		totalPages = (len(m.filtered) + itemsPerPage - 1) / itemsPerPage
	}
	currentPage := 1
	if itemsPerPage > 0 {
		currentPage = (m.cursor / itemsPerPage) + 1
	}
	if currentPage > totalPages {
		currentPage = totalPages
	}

	pageInfo := ""
	if len(m.filtered) > 0 {
		pageInfo = fmt.Sprintf(" │ %s %s",
			styleDim.Render("Page:"),
			lipgloss.NewStyle().Foreground(tokyoCyan).Bold(true).Render(fmt.Sprintf("%d/%d (#%d of %d)", currentPage, totalPages, m.cursor+1, len(m.filtered))),
		)
	}

	filterBar := fmt.Sprintf("%s %s │ %s %s │ %s %s │ %s %d%s",
		styleDim.Render("Tier:"),
		lipgloss.NewStyle().Foreground(tokyoYellow).Bold(true).Render(dispTier),
		styleDim.Render("Source:"),
		styleBadgeSource.Render(srcLabel),
		styleDim.Render("Filter:"),
		styleDim.Render(func() string {
			if m.searchFilter == "" {
				return "—"
			}
			return m.searchFilter
		}()),
		styleGreen.Render("◍"),
		len(m.filtered),
		pageInfo,
	)

	if m.loading {
		loadingView := stylePane.Copy().Width(m.width-4).Height(paneHeight).Align(lipgloss.Center, lipgloss.Center).Render(
			lipgloss.JoinVertical(lipgloss.Center,
				fmt.Sprintf("  %s Searching multi-trackers for '%s'...", m.spinner.View(), m.searchInput.Value()),
				"",
				styleDim.Render("◍ ThePirateBay • YTS • Nyaa • AnimeTosho"),
			),
		)
		return lipgloss.JoinVertical(lipgloss.Left, searchRow, filterBar, loadingView)
	}

	if len(m.results) == 0 && !m.loading {
		emptyView := stylePane.Width(m.width-4).Height(paneHeight).Align(lipgloss.Center, lipgloss.Center).Render(
			lipgloss.JoinVertical(lipgloss.Center,
				styleTitle.Render("No torrents found yet"),
				"",
				styleDim.Render("Press [i] and type your media query to search"),
				styleDim.Render("Examples: Frieren • Interstellar 1080p • One Piece • Doraemon"),
			),
		)
		return lipgloss.JoinVertical(lipgloss.Left, searchRow, filterBar, emptyView)
	}

	// Split pane: Left list 60%, Right inspector 40%
	leftWidth := int(float64(m.width) * 0.60)
	if leftWidth < 38 {
		leftWidth = 38
	}
	rightWidth := m.width - leftWidth - 4
	if rightWidth < 22 {
		rightWidth = 22
		leftWidth = m.width - rightWidth - 4
	}

	start := m.scrollOffset
	end := start + itemsPerPage
	if end > len(m.filtered) {
		end = len(m.filtered)
	}

	var leftLines []string
	innerW := leftWidth - 4 // border 2 + padding 2

	for idx := start; idx < end; idx++ {
		it := m.filtered[idx]
		isSelected := idx == m.cursor

		srcBadge := styleBadgeSource.Render(func() string {
			switch it.Source {
			case "ThePirateBay":
				return "TPB"
			case "AnimeTosho":
				return "TOSH"
			default:
				return truncate(strings.ToUpper(it.Source), 4)
			}
		}())

		seedStyle := styleBadgeSeedersLow
		if it.Seeders >= 30 {
			seedStyle = styleBadgeSeedersHigh
		} else if it.Seeders >= 8 {
			seedStyle = styleBadgeSeedersMid
		}
		seedBadge := seedStyle.Render(fmt.Sprintf("▲%d", it.Seeders))
		qShort := qualityShort[it.Tier]
		if qShort == "" {
			qShort = "HD"
		}
		qTag := truncate(qShort, 7)

		// Calculate available width for title strictly to prevent line-wrapping:
		maxTitle := innerW - 30
		if maxTitle < 8 {
			maxTitle = 8
		}
		titleDisp := truncateRunes(it.Title, maxTitle)

		var line1 string
		var line2 string

		if isSelected {
			arrow := lipgloss.NewStyle().Foreground(tokyoCyan).Bold(true).Render("▶")
			num := lipgloss.NewStyle().Foreground(tokyoCyan).Bold(true).Render(fmt.Sprintf("%2d.", idx+1))
			qualityBadge := lipgloss.NewStyle().Background(tokyoYellow).Foreground(tokyoBgDark).Bold(true).Padding(0, 1).Render(qTag)
			titleStyled := lipgloss.NewStyle().
				Background(lipgloss.Color("#2d4fa6")).
				Foreground(lipgloss.Color("#ffffff")).
				Bold(true).
				Render(" " + titleDisp + " ")

			line1 = fmt.Sprintf("%s %s %s %s %s %s", arrow, num, srcBadge, seedBadge, qualityBadge, titleStyled)

			// Line 2 illuminated when selected
			barInd := lipgloss.NewStyle().Foreground(tokyoCyan).Bold(true).Render("│")
			sizeVal := lipgloss.NewStyle().Foreground(tokyoGreen).Bold(true).Render(it.Size)
			codecVal := lipgloss.NewStyle().Foreground(tokyoYellow).Bold(true).Render(getCodecBadge(it.Codec))
			catVal := lipgloss.NewStyle().Foreground(tokyoFg).Render(truncate(it.Category, 14))
			line2 = fmt.Sprintf("   %s %s %s • %s • %s", barInd, styleDim.Render("Size:"), sizeVal, codecVal, catVal)
		} else {
			arrow := " "
			num := styleDim.Render(fmt.Sprintf("%2d.", idx+1))
			qualityBadge := lipgloss.NewStyle().Foreground(tokyoBorder).Render(" " + qTag + " ")
			titleStyled := styleTitle.Render(titleDisp)

			line1 = fmt.Sprintf("%s %s %s %s %s %s", arrow, num, srcBadge, seedBadge, qualityBadge, titleStyled)
			line2 = styleDim.Render(fmt.Sprintf("     Size: %s • %s • %s", it.Size, it.Codec, truncate(it.Category, 14)))
		}

		leftLines = append(leftLines, line1, line2)
	}

	// Scroll indicator or status line
	if end < len(m.filtered) {
		leftLines = append(leftLines, styleDim.Render(fmt.Sprintf("  ▼ %d more below (PgDn)...", len(m.filtered)-end)))
	} else if start > 0 {
		leftLines = append(leftLines, styleDim.Render("  ▲ end of list (PgUp)"))
	} else {
		leftLines = append(leftLines, "")
	}

	// Pad or clamp leftLines so it is EXACTLY usableLines
	for len(leftLines) < usableLines {
		leftLines = append(leftLines, "")
	}
	if len(leftLines) > usableLines {
		leftLines = leftLines[:usableLines]
	}

	leftContent := strings.Join(leftLines, "\n")
	leftPane := stylePaneFocused.Copy().Width(leftWidth).Height(paneHeight).Render(leftContent)

	// Right pane: Inspector preview card
	var rightPane string
	if len(m.filtered) > 0 && m.cursor < len(m.filtered) {
		it := m.filtered[m.cursor]
		healthText, healthStyle := getHealthBadge(it.Seeders)

		hash := ""
		if idx := strings.Index(it.Magnet, "btih:"); idx != -1 {
			h := it.Magnet[idx+5:]
			if amp := strings.Index(h, "&"); amp != -1 {
				h = h[:amp]
			}
			if len(h) > 12 {
				hash = h[:12] + "…" + h[len(h)-4:]
			} else {
				hash = h
			}
		}

		episodeHint := "Single release"
		if strings.Contains(strings.ToLower(it.Title), "s0") || strings.Contains(strings.ToLower(it.Title), "season") || strings.Contains(strings.ToLower(it.Title), "batch") {
			episodeHint = "Season/Batch pack"
		}

		div := styleDim.Render(strings.Repeat("─", max(8, rightWidth-4)))
		var rightLines []string
		rightLines = append(rightLines,
			styleTitle.Copy().Foreground(tokyoCyan).Render("◍ Inspector Preview"),
			div,
			fmt.Sprintf("%s %s", styleDim.Render("Title:"), styleTitle.Render(truncateRunes(it.Title, rightWidth-10))),
			fmt.Sprintf("%s %s", styleDim.Render("Health:"), healthStyle.Render(healthText)),
			fmt.Sprintf("%s %s  %s %s", styleDim.Render("Quality:"), lipgloss.NewStyle().Foreground(tokyoYellow).Bold(true).Render(qualityShort[it.Tier]), styleDim.Render("Size:"), styleGreen.Bold(true).Render(it.Size)),
			fmt.Sprintf("%s %s  %s %s", styleDim.Render("Codec:"), styleAccent.Render(getCodecBadge(it.Codec)), styleDim.Render("Source:"), styleBadgeSource.Render(it.Source)),
			fmt.Sprintf("%s %s  %s %s", styleDim.Render("Seeds:"), styleBadgeSeedersHigh.Render(fmt.Sprintf("%d ▲", it.Seeders)), styleDim.Render("Peers:"), styleDim.Render(fmt.Sprintf("%d ▼", it.Leechers))),
			fmt.Sprintf("%s %s", styleDim.Render("Hash:"), styleDim.Render(hash)),
			fmt.Sprintf("%s %s", styleDim.Render("Type:"), styleDim.Render(episodeHint)),
			div,
			lipgloss.NewStyle().Foreground(tokyoCyan).Bold(true).Render("Quick Actions:"),
			fmt.Sprintf(" %s Download via aria2", styleAccent.Render("[Enter]")),
			fmt.Sprintf(" %s Stream Zero-Disk", styleGreen.Bold(true).Render("[p]")),
		)

		for len(rightLines) < usableLines {
			rightLines = append(rightLines, "")
		}
		if len(rightLines) > usableLines {
			rightLines = rightLines[:usableLines]
		}
		rightContent := strings.Join(rightLines, "\n")
		rightPane = stylePane.Copy().Width(rightWidth).Height(paneHeight).Render(rightContent)
	} else {
		rightPane = stylePane.Copy().Width(rightWidth).Height(paneHeight).Align(lipgloss.Center, lipgloss.Center).Render(styleDim.Render("No selection"))
	}

	topSection := searchRow + "\n" + filterBar
	if m.showFilterInput {
		topSection += "\n" + m.filterInput.View()
	}

	panes := lipgloss.JoinHorizontal(lipgloss.Top, leftPane, rightPane)
	return lipgloss.JoinVertical(lipgloss.Left, topSection, panes)
}

func (m model) viewDownloads() string {
	if len(m.tasks) == 0 {
		empty := stylePane.Width(m.width - 4).Height(m.height - 8).Align(lipgloss.Center, lipgloss.Center).Render(
			lipgloss.JoinVertical(lipgloss.Center,
				styleTitle.Render("No active downloads in aria2 queue"),
				styleDim.Render("Your queue is currently idle"),
				"",
				styleDim.Render("Go to [1: Search] and press [Enter] on any torrent"),
				styleDim.Render("or run: torq \"Interstellar 1080p\""),
			),
		)
		return empty
	}

	var lines []string
	header := fmt.Sprintf("%s %s %s %s %s",
		styleAccent.Render(fmt.Sprintf("%d Active Downloads", len(m.tasks))),
		styleDim.Render("│"),
		styleDim.Render("Aria2 Daemon (Port 6800)"),
		styleDim.Render("│"),
		styleDim.Render(fmt.Sprintf("Cap: %s", func() string {
			if m.config.MaxDownloadLimit == "0" {
				return "Unlimited"
			}
			return m.config.MaxDownloadLimit
		}())),
	)
	lines = append(lines, header, "")

	for i, t := range m.tasks {
		isSel := i == m.dlCursor
		name := getTaskDisplayName(t)
		tot, _ := strconv.ParseInt(t.TotalLength, 10, 64)
		done, _ := strconv.ParseInt(t.CompletedLength, 10, 64)
		spd, _ := strconv.ParseInt(t.DownloadSpeed, 10, 64)
		pct := 0.0
		if tot > 0 {
			pct = float64(done) / float64(tot) * 100
		}
		barW := m.width - 32
		if barW > 40 {
			barW = 40
		}
		if barW < 12 {
			barW = 12
		}
		bar := renderProgressBar(pct, barW, tokyoCyan)
		if t.Status == "paused" {
			bar = renderProgressBar(pct, barW, tokyoYellow)
		}

		nameStyle := styleTitle
		if isSel {
			nameStyle = styleTabActive.Copy().Width(m.width - 6)
		}
		line1 := nameStyle.Render(func() string {
			prefix := "  "
			if isSel {
				prefix = "▶ "
			}
			return prefix + truncateRunes(name, m.width-10)
		}())

		statusTag := fmt.Sprintf("[%s]", strings.ToUpper(t.Status))
		if t.Status == "active" {
			statusTag = styleGreen.Render("[ACTIVE]")
		} else if t.Status == "paused" {
			statusTag = styleYellow.Render("[PAUSED]")
		}

		line2 := fmt.Sprintf("     %s %5.1f%%  %s  %s/%s  ▲%s seeds  %s",
			bar, pct, styleGreen.Render(formatSpeed(spd)), formatBytes(done), formatBytes(tot), t.NumSeeders, statusTag,
		)
		lines = append(lines, line1, line2, "")
	}

	content := strings.Join(lines, "\n")
	return stylePaneFocused.Copy().Width(m.width - 2).Height(m.height - 6).Render(content)
}

func (m model) viewStream() string {
	title := styleTitle.Copy().Foreground(tokyoCyan).Render("⚡ TORQ STREAM ENGINE — ZERO-DISK ARCHITECTURE")
	guarantee := stylePane.Copy().BorderForeground(tokyoGreen).Width(m.width - 6).Render(
		lipgloss.JoinVertical(lipgloss.Left,
			styleGreen.Render("🔒 ZERO-DISK GUARANTEE"),
			styleDim.Render("• Ephemeral RAM/cache active. Zero permanent files saved to storage."),
			styleDim.Render("• Bandwidth is strictly isolated to your selected video file."),
			styleDim.Render("• Streams directly into Rex Player / ExoPlayer via Android Intent."),
		),
	)

	var activeView string

	switch m.streamState {
	case StreamStateIdle:
		activeView = stylePane.Copy().Width(m.width-6).Height(12).Align(lipgloss.Center, lipgloss.Center).Render(
			lipgloss.JoinVertical(lipgloss.Center,
				styleTitle.Render("No active stream"),
				"",
				styleDim.Render("Select any torrent in [1: Search] and press [p] to stream immediately"),
				styleDim.Render("or from command line: torq stream \"Interstellar\""),
				"",
				styleAccent.Render("Supports HEVC x265, AVC x264, AV1 with automatic season pack file isolation"),
			),
		)

	case StreamStateConnecting:
		activeView = stylePaneFocused.Copy().Width(m.width - 6).Render(
			lipgloss.JoinVertical(lipgloss.Left,
				styleTitle.Render("Connecting to Swarm"),
				"",
				fmt.Sprintf("  %s %s", m.spinner.View(), styleAccent.Render(m.streamStatusMsg)),
				"",
				styleDim.Render(fmt.Sprintf("Torrent: %s", m.streamItem.Title)),
				styleDim.Render("Resolving metadata, tracker handshakes, and video file container..."),
			),
		)

	case StreamStateSelectingEpisode:
		var fileRows []string
		fileRows = append(fileRows, styleTitle.Render("Multi-File Release: Choose Episode to Stream:"), "")
		for idx, f := range m.streamFiles {
			isSel := idx == m.streamFileCur
			line := fmt.Sprintf("[%02d] %s (%s)", idx+1, f.Name, formatBytes(f.Length))
			if isSel {
				line = styleTabActive.Render("▶ " + line)
			} else {
				line = "   " + line
			}
			fileRows = append(fileRows, line)
		}
		activeView = stylePaneFocused.Copy().Width(m.width - 6).Render(strings.Join(fileRows, "\n"))

	case StreamStateBuffering, StreamStatePlaying:
		var bufferedBytes int64 = 0
		var totBytes int64 = m.streamChosen.Length
		speedDown := "0.00 MiB/s"
		speedUp := "0.00 MiB/s"
		livePeers := 0

		if m.streamStats != nil {
			if m.streamStats.Live != nil {
				bufferedBytes = m.streamStats.Live.Snapshot.DownloadedBytes
				speedDown = m.streamStats.Live.DownloadSpeed.HumanReadable
				speedUp = m.streamStats.Live.UploadSpeed.HumanReadable
				livePeers = m.streamStats.Live.Snapshot.PeerStats.Live
			}
			if bufferedBytes == 0 && m.streamStats.ProgressBytes > 0 {
				bufferedBytes = m.streamStats.ProgressBytes
			}
			if totBytes <= 0 && m.streamStats.TotalBytes > 0 {
				totBytes = m.streamStats.TotalBytes
			}
		}

		pct := 0.0
		if totBytes > 0 {
			pct = float64(bufferedBytes) / float64(totBytes) * 100
			if pct > 100 {
				pct = 100
			}
		}

		bar := renderProgressBar(pct, 32, tokyoGreen)
		if m.streamPaused {
			bar = renderProgressBar(pct, 32, tokyoYellow)
		}

		statusLabel := styleGreen.Render("▶ STREAMING LIVE TO PLAYER")
		if m.streamPaused {
			statusLabel = styleYellow.Render("❚❚ PAUSED")
		}

		lanLine := ""
		if m.streamLanURL != "" {
			lanLine = fmt.Sprintf("\n%s %s", styleDim.Render("🌐 Wi-Fi / TV LAN:    "), styleAccent.Render(m.streamLanURL))
		}

		activeView = stylePaneFocused.Copy().Width(m.width - 6).Render(
			lipgloss.JoinVertical(lipgloss.Left,
				fmt.Sprintf("%s %s", styleTitle.Render("Media:"), styleTitle.Render(truncate(m.streamItem.Title, m.width-18))),
				fmt.Sprintf("%s %s (%s)", styleDim.Render("File: "), styleYellow.Render(truncate(m.streamChosen.Name, m.width-25)), formatBytes(m.streamChosen.Length)),
				fmt.Sprintf("%s %s │ %s", styleDim.Render("Codec:"), styleAccent.Render(getCodecBadge(m.streamCodec)), statusLabel),
				"",
				fmt.Sprintf("Buffer: [%s] %5.1f%% (%s / %s)", bar, pct, formatBytes(bufferedBytes), formatBytes(totBytes)),
				fmt.Sprintf("Rate:   %s ▼ %s  %s ▲ %s │ Swarm: %s %d peers",
					styleGreen.Render("Down:"), speedDown,
					styleDim.Render("Up:"), speedUp,
					styleYellow.Render("●"), livePeers,
				),
				"",
				fmt.Sprintf("%s %s%s", styleDim.Render("🔗 Rex Player / Local:"), styleAccent.Render(m.streamURL), lanLine),
			),
		)

	case StreamStateError:
		activeView = stylePane.Copy().BorderForeground(tokyoRed).Width(m.width - 6).Render(
			lipgloss.JoinVertical(lipgloss.Left,
				styleRed.Render("✖ Stream Initialization Failed"),
				"",
				styleDim.Render(m.streamError),
				"",
				styleDim.Render("Try choosing another release with more seeders or download via aria2c."),
			),
		)
	}

	return lipgloss.JoinVertical(lipgloss.Left, title, "", guarantee, "", activeView)
}

func (m model) viewSettings() string {
	cfg := m.config
	downCap := cfg.MaxDownloadLimit
	if downCap == "0" {
		downCap = "Unlimited"
	}
	upCap := cfg.MaxUploadLimit
	if upCap == "0" {
		upCap = "Unlimited"
	}

	left := stylePaneFocused.Copy().Width(m.width/2 - 2).Height(m.height - 8).Render(
		lipgloss.JoinVertical(lipgloss.Left,
			styleTitle.Copy().Foreground(tokyoCyan).Render("Bandwidth & Torq Daemon"),
			"",
			fmt.Sprintf("%s %s", styleDim.Render("Download Cap:"), styleGreen.Render(downCap)),
			fmt.Sprintf("%s %s", styleDim.Render("Upload Cap:  "), styleGreen.Render(upCap)),
			"",
			styleDim.Render("────────────────────────────────"),
			"",
			styleDim.Render("Download Dir:"),
			styleAccent.Render(getDownloadsDir()),
			"",
			styleDim.Render("Optimized Trackers:"),
			styleDim.Render(fmt.Sprintf("%d high-speed trackers injected", len(topTrackers))),
			"",
			stylePane.Copy().Width(m.width/2 - 8).Render(
				lipgloss.JoinVertical(lipgloss.Left,
					styleTitle.Render("CLI Bandwidth Control:"),
					styleDim.Render("torq limit <speed>       e.g. torq limit 2M"),
					styleDim.Render("torq limit <down> <up>  e.g. torq limit 3M 500K"),
					styleDim.Render("torq limit 0            Remove all caps"),
					"",
					styleAccent.Render("Press [l] to toggle 2M cap instantly"),
				),
			),
		),
	)

	right := stylePane.Copy().Width(m.width/2 - 2).Height(m.height - 8).Render(
		lipgloss.JoinVertical(lipgloss.Left,
			styleTitle.Render("Navigation & Keybindings"),
			"",
			fmt.Sprintf("%s  Switch tabs", styleAccent.Render("[Tab] / [Shift+Tab] / [1-4]")),
			fmt.Sprintf("%s  Search / Type query", styleAccent.Render("[i]")),
			fmt.Sprintf("%s  Filter results fuzzy", styleAccent.Render("[/]")),
			fmt.Sprintf("%s  Navigate items", styleAccent.Render("[▲/▼] / [j/k]")),
			fmt.Sprintf("%s  Queue download", styleAccent.Render("[Enter] / [d]")),
			fmt.Sprintf("%s  Stream Zero-Disk (Rex)", styleAccent.Render("[p]")),
			fmt.Sprintf("%s  Copy magnet link", styleAccent.Render("[c] / [m]")),
			fmt.Sprintf("%s  Pause/Resume download", styleAccent.Render("[Space] in Queue")),
			fmt.Sprintf("%s  Cancel download / stream", styleAccent.Render("[x]")),
			"",
			styleTitle.Render("Termux & Android Engine"),
			styleDim.Render("✔ Automatic fallback DNS (Termux resolv fix)"),
			styleDim.Render("✔ Ephemeral zero-disk streaming via rqbit"),
			styleDim.Render("✔ Native am start Intent for Rex / ExoPlayer"),
			styleDim.Render("✔ Full aarch64 native build (Zero Python)"),
		),
	)

	return lipgloss.JoinHorizontal(lipgloss.Top, left, right)
}

// ========== SELF UPDATE & STANDALONE CLI ==========

func fetchBinary(targetURL string) ([]byte, error) {
	client := &http.Client{Timeout: 30 * time.Second}
	req, err := http.NewRequest("GET", targetURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Linux; Android 14) torq-updater")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d from %s", resp.StatusCode, targetURL)
	}
	return io.ReadAll(resp.Body)
}

func selfUpdate() {
	fmt.Printf("%sChecking for updates from GitHub...%s\n", Cyan, Reset)
	targetPath, err := os.Executable()
	if err != nil {
		targetPath, err = exec.LookPath("torq")
		if err != nil {
			targetPath = "/data/data/com.termux/files/usr/bin/torq"
		}
	}

	arch := runtime.GOARCH
	goos := runtime.GOOS
	if goos == "android" {
		goos = "linux"
	}
	ext := ""
	if goos == "windows" {
		ext = ".exe"
	}

	assetName := fmt.Sprintf("torq-%s-%s%s", goos, arch, ext)
	downloadURL := fmt.Sprintf("https://github.com/novachrono09/torq/releases/latest/download/%s", assetName)
	newCode, err := fetchBinary(downloadURL)
	if err != nil {
		downloadURL = fmt.Sprintf("https://github.com/novachrono09/torq/releases/download/v%s/%s", Version, assetName)
		newCode, err = fetchBinary(downloadURL)
	}
	if err != nil || len(newCode) == 0 {
		fmt.Printf("%sUpdate failed: %v%s\n", Red, err, Reset)
		return
	}

	tmpFile := targetPath + ".tmp"
	if err := os.WriteFile(tmpFile, newCode, 0755); err != nil {
		fmt.Printf("%sUpdate failed writing temp file: %v%s\n", Red, err, Reset)
		return
	}
	if runtime.GOOS == "windows" {
		oldFile := targetPath + ".old"
		_ = os.Remove(oldFile)
		_ = os.Rename(targetPath, oldFile)
	}
	if err := os.Rename(tmpFile, targetPath); err != nil {
		fmt.Printf("%sUpdate failed replacing binary: %v%s\n", Red, err, Reset)
		return
	}

	fmt.Printf("%s✔ Successfully updated torq to the latest version!%s\n", Green, Reset)
}

// ========== MAIN DISPATCHER ==========

func main() {
	sourceFlag := flag.String("s", "all", "Tracker source to query (all, tpb, yts, nyaa, tosho)")
	qualityFlag := flag.String("q", "all", "Filter by quality section (highest, high, medium, low)")
	listFlag := flag.Bool("l", false, "List search results with sections and exit")
	magnetFlag := flag.Bool("m", false, "Print magnet link of top result and exit")
	downloadFlag := flag.Bool("d", false, "Instantly download top result via aria2c")
	streamFlag := flag.Bool("p", false, "Stream top result immediately in video player (Rex Player)")
	flag.BoolVar(streamFlag, "stream", false, "Stream top result immediately in video player (Rex Player)")
	updateFlag := flag.Bool("u", false, "Check for and install updates from GitHub")
	versionFlag := flag.Bool("v", false, "Show program version and exit")

	flag.Usage = func() {
		fmt.Printf("%s⚡ torq %s - Ultra-Fast Terminal Media & Zero-Disk Streaming Engine%s\n\n", Bold, Version, Reset)
		fmt.Println("Usage: torq [flags] [query | stream | queue | cancel | pause | resume | limit]")
		fmt.Println("\nCommands:")
		fmt.Println("  torq stream <query|magnet>  Stream video directly in Rex Player (Zero-Disk)")
		fmt.Println("  torq queue                  View active downloads and aria2 queue")
		fmt.Println("  torq limit [speed]          Set or view download speed limit (e.g. 2M, 500K, 0)")
		fmt.Println("  torq cancel [all | N]       Cancel active background download(s)")
		fmt.Println("  torq pause  [all | N]       Pause active background download(s)")
		fmt.Println("  torq resume [all | N]       Resume paused background download(s)")
		fmt.Println("\nFlags:")
		flag.PrintDefaults()
	}

	flag.Parse()

	if *versionFlag {
		fmt.Printf("torq %s\n", Version)
		return
	}

	if *updateFlag {
		selfUpdate()
		return
	}

	args := flag.Args()
	firstWord := ""
	if len(args) > 0 {
		firstWord = strings.ToLower(args[0])
	}

	// Subcommand: limit
	if firstWord == "limit" || firstWord == "throttle" || firstWord == "speed" {
		downArg := ""
		upArg := ""
		if len(args) > 1 {
			downArg = args[1]
		}
		if len(args) > 2 {
			upArg = args[2]
		}
		handleLimitCommand(downArg, upArg)
		return
	}

	// Subcommand: pause / resume / cancel
	if firstWord == "pause" {
		target := "all"
		if len(args) > 1 {
			target = strings.ToLower(args[1])
		}
		pauseDownloads(target)
		return
	}
	if firstWord == "resume" || firstWord == "unpause" {
		target := "all"
		if len(args) > 1 {
			target = strings.ToLower(args[1])
		}
		resumeDownloads(target)
		return
	}
	if firstWord == "cancel" || firstWord == "stop" {
		target := "all"
		if len(args) > 1 {
			target = strings.ToLower(args[1])
		}
		cancelDownloads(target)
		return
	}

	// Subcommand: queue
	if firstWord == "queue" || firstWord == "q" {
		dest := getDownloadsDir()
		ensureAriaDaemon(dest)
		m := initialModel("", *sourceFlag, *qualityFlag, TabDownloads)
		p := tea.NewProgram(m, tea.WithAltScreen())
		if _, err := p.Run(); err != nil {
			fmt.Printf("TUI error: %v\n", err)
		}
		return
	}

	// Subcommand: stream
	if firstWord == "stream" || firstWord == "play" {
		target := strings.TrimSpace(strings.Join(args[1:], " "))
		if target == "" {
			fmt.Println("Provide a query or magnet link to stream: torq stream \"Interstellar\"")
			return
		}

		var item TorrentItem
		if strings.HasPrefix(target, "magnet:?") {
			item = TorrentItem{
				Title:  "Direct Magnet Stream",
				Magnet: target,
				Source: "Magnet",
			}
		} else {
			fmt.Fprintf(os.Stderr, "%sSearching multi-trackers to stream '%s'...%s\n", Cyan, target, Reset)
			raw := performSearch(target, *sourceFlag)
			if len(raw) == 0 {
				fmt.Printf("No streamable releases found for '%s'.\n", target)
				return
			}
			sort.Slice(raw, func(i, j int) bool { return raw[i].Seeders > raw[j].Seeders })
			item = raw[0]
		}

		m := initialModel("", *sourceFlag, *qualityFlag, TabStream)
		m.streamState = StreamStateConnecting
		m.streamItem = item
		m.streamStatusMsg = "Initializing rqbit & discovering tracker swarm..."

		p := tea.NewProgram(m, tea.WithAltScreen())
		go func() {
			time.Sleep(100 * time.Millisecond)
			p.Send(startStreamCmd(item)())
		}()

		if _, err := p.Run(); err != nil {
			fmt.Printf("TUI error: %v\n", err)
		}
		return
	}

	// Standalone flags: list, magnet, download, stream top
	if *listFlag || *magnetFlag || *downloadFlag || *streamFlag {
		queryStr := strings.Join(args, " ")
		if queryStr == "" {
			fmt.Println("Provide a search query: torq -d \"Interstellar\"")
			return
		}
		raw := performSearch(queryStr, *sourceFlag)
		if len(raw) == 0 {
			fmt.Printf("No results found for '%s'.\n", queryStr)
			return
		}
		sort.Slice(raw, func(i, j int) bool { return raw[i].Seeders > raw[j].Seeders })

		if *magnetFlag {
			fmt.Println(raw[0].Magnet)
			return
		}
		if *downloadFlag {
			dest := getDownloadsDir()
			ensureAriaDaemon(dest)
			_, err := addMagnet(raw[0].Magnet, dest)
			if err != nil {
				fmt.Printf("Download error: %v\n", err)
				return
			}
			sendNotification("Torq Download Queued", raw[0].Title)
			fmt.Printf("Queued: %s (%s)\n", raw[0].Title, raw[0].Size)
			return
		}
		if *streamFlag {
			m := initialModel("", *sourceFlag, *qualityFlag, TabStream)
			m.streamState = StreamStateConnecting
			m.streamItem = raw[0]
			m.streamStatusMsg = "Initializing rqbit & discovering tracker swarm..."
			p := tea.NewProgram(m, tea.WithAltScreen())
			go func() {
				time.Sleep(100 * time.Millisecond)
				p.Send(startStreamCmd(raw[0])())
			}()
			if _, err := p.Run(); err != nil {
				fmt.Printf("TUI error: %v\n", err)
			}
			return
		}

		// List mode
		for i, it := range raw {
			if i >= 30 {
				break
			}
			fmt.Printf("[%2d] [%s] %s (%s) ▲%d\n", i+1, it.Source, it.Title, it.Size, it.Seeders)
		}
		return
	}

	query := strings.Join(args, " ")

	// Fallback if not TTY
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		if query == "" {
			fmt.Print("Search torrents for: ")
			reader := bufio.NewReader(os.Stdin)
			q, _ := reader.ReadString('\n')
			query = strings.TrimSpace(q)
		}
		raw := performSearch(query, *sourceFlag)
		for i, it := range raw {
			if i >= 30 {
				break
			}
			fmt.Printf("[%2d] %s | %s | %s\n", i+1, it.Title, it.Size, it.Source)
		}
		return
	}

	// Interactive Bubble Tea TUI
	m := initialModel(query, *sourceFlag, *qualityFlag, TabSearch)
	p := tea.NewProgram(m, tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Printf("TUI error: %v\n", err)
		os.Exit(1)
	}
}
