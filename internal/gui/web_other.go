//go:build !windows

package gui

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Run opens the GUI in the browser. Without a desktop (an SSH session, a
// server) it only explains the command line, unless force is set
// (mcconv gui).
func Run(force bool) error {
	if !force && !hasDesktop() {
		return errors.New("no desktop was found (DISPLAY / WAYLAND_DISPLAY are not set)\n" +
			"usage: mcconv <input world> <output world>   (mcconv -h shows the options)\n" +
			"to open the GUI in a browser anyway: mcconv gui")
	}
	// dropped files a mcconv ended by kill -9 or a power cut left behind
	go removeStaleDrops()
	store := openUIStore(settingsPath())
	ja := systemJapanese()
	switch store.get("mcconv.lang") {
	case "ja":
		ja = true
	case "en":
		ja = false
	}
	uiEnglish.Store(!ja)
	title := "mcconv — Java ⇄ Bedrock world converter"
	if ja {
		title = "mcconv — Java ⇄ 統合版 ワールド変換"
	}
	tool := dialogTool()
	s := newWebServer(store, title, map[string]any{
		"dialog":  tool != "",
		"example": filepath.Join(home(), ".minecraft", "saves", "World"),
	}, func(app *App) map[string]any {
		return map[string]any{
			"mcCanDrop": func() bool { return true },
			"mcPickFolder": func(title, initial string) string {
				return runDialog(tool, "folder", title, initial, "", "")
			},
			"mcPickWorldFile": func() string {
				return runDialog(tool, "open", tr("変換するワールドのファイルを選択", "Choose the world file to convert"), home(), "",
					tr("Minecraft のワールド", "Minecraft worlds")+"|*.mcworld *.zip")
			},
			"mcExport": func(dir, target, name string) (string, error) {
				return app.Export(dir, target, name, func(defName, ext string) string {
					if tool == "" { // nothing to ask with: the Downloads folder
						return freeName(filepath.Join(downloadsDir(), defName))
					}
					filter := tr("統合版のワールド", "Bedrock worlds") + "|*.mcworld"
					if ext == "zip" {
						filter = tr("zip ファイル", "Zip files") + "|*.zip"
					}
					p := runDialog(tool, "save", tr("ワールドを保存", "Save the world"), downloadsDir(), defName, filter)
					if p != "" && !strings.EqualFold(filepath.Ext(p), "."+ext) {
						p += "." + ext
					}
					return p
				})
			},
			"mcOpen":     openFolder,
			"mcOpenEULA": func() error { return openURL(eulaURL) },
		}
	})
	l, url, err := s.listen()
	if err != nil {
		return err
	}
	stop := make(chan struct{})
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	go func() { <-sig; close(stop) }()

	if ja {
		fmt.Fprintf(os.Stderr, "mcconv の画面をブラウザで開きます。開かないときは、このアドレスを開いてください:\n  %s\n終わるときは、ブラウザのタブを閉じるか Ctrl+C を押します。\n", url)
	} else {
		fmt.Fprintf(os.Stderr, "Opening mcconv in your browser. If it does not open, open this address:\n  %s\nTo quit, close the browser tab or press Ctrl+C.\n", url)
	}
	if err := openURL(url); err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
	// a closed tab ends mcconv after a short while (a reload comes back in
	// time); nobody opening the page at all ends it after 10 minutes
	s.serveUntilIdle(l, stop, 15*time.Second, 10*time.Minute)
	return nil
}

func hasDesktop() bool {
	return os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("TERMUX_VERSION") != ""
}

// systemJapanese reports whether the system language is Japanese.
func systemJapanese() bool {
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := os.Getenv(k); v != "" {
			return strings.HasPrefix(v, "ja")
		}
	}
	return false
}

// openURL opens an address in the user's browser.
func openURL(u string) error {
	for _, c := range [][]string{{"xdg-open"}, {"termux-open-url"}, {"gio", "open"}, {"sensible-browser"}, {"x-www-browser"}} {
		if _, err := exec.LookPath(c[0]); err != nil {
			continue
		}
		cmd := exec.Command(c[0], append(c[1:], u)...)
		if err := cmd.Start(); err == nil {
			go cmd.Wait()
			return nil
		}
	}
	return errors.New(tr("ブラウザを開けませんでした", "Could not open the browser"))
}

// openFolder shows a folder (or the folder holding a file) in the file
// manager.
func openFolder(path string) error {
	if fi, err := os.Stat(path); err == nil && !fi.IsDir() {
		path = filepath.Dir(path)
	}
	for _, c := range [][]string{{"xdg-open"}, {"gio", "open"}, {"termux-open"}} {
		if _, err := exec.LookPath(c[0]); err != nil {
			continue
		}
		cmd := exec.Command(c[0], append(c[1:], path)...)
		if err := cmd.Start(); err == nil {
			go cmd.Wait()
			return nil
		}
	}
	return errors.New(tr("フォルダを開けませんでした: ", "Could not open the folder: ") + path)
}

// downloadsDir is the user's Downloads folder (the home folder if there is
// none).
func downloadsDir() string {
	if out, err := exec.Command("xdg-user-dir", "DOWNLOAD").Output(); err == nil {
		if d := strings.TrimSpace(string(out)); d != "" && d != home() {
			if st, err := os.Stat(d); err == nil && st.IsDir() {
				return d
			}
		}
	}
	d := filepath.Join(home(), "Downloads")
	if st, err := os.Stat(d); err == nil && st.IsDir() {
		return d
	}
	return home()
}

// freeName returns path, or "name (2).ext" and so on if it exists.
func freeName(path string) string {
	ext := filepath.Ext(path)
	base := strings.TrimSuffix(path, ext)
	for i := 2; ; i++ {
		if _, err := os.Lstat(path); os.IsNotExist(err) {
			return path
		}
		path = base + " (" + strconv.Itoa(i) + ")" + ext
	}
}

// dialogTool picks the program that shows file dialogs: kdialog on KDE,
// else zenity, else kdialog; "" if neither is installed.
func dialogTool() string {
	have := func(p string) bool { _, err := exec.LookPath(p); return err == nil }
	if !hasDesktop() || os.Getenv("TERMUX_VERSION") != "" {
		return ""
	}
	kde := strings.Contains(strings.ToUpper(os.Getenv("XDG_CURRENT_DESKTOP")), "KDE")
	switch {
	case kde && have("kdialog"):
		return "kdialog"
	case have("zenity"):
		return "zenity"
	case have("kdialog"):
		return "kdialog"
	}
	return ""
}

var dialogMu sync.Mutex // one dialog at a time

// runDialog shows a folder ("folder"), open ("open") or save ("save")
// dialog and returns the chosen path, or "" if canceled. filter is
// "name|*.a *.b".
func runDialog(tool, kind, title, dir, name, filter string) string {
	if tool == "" {
		return ""
	}
	dialogMu.Lock()
	defer dialogMu.Unlock()
	fname, patterns, _ := strings.Cut(filter, "|")
	start := dir
	if name != "" {
		start = filepath.Join(dir, name)
	}
	var args []string
	if tool == "zenity" {
		args = []string{"--file-selection", "--title=" + title}
		if start != "" {
			if kind != "save" && name == "" {
				start += "/" // open inside the folder
			}
			args = append(args, "--filename="+start)
		}
		switch kind {
		case "folder":
			args = append(args, "--directory")
		case "save":
			args = append(args, "--save", "--confirm-overwrite")
		}
		if patterns != "" {
			args = append(args, "--file-filter="+fname+" | "+patterns)
		}
	} else {
		if start == "" {
			start = home()
		}
		switch kind {
		case "folder":
			args = []string{"--getexistingdirectory", start}
		case "open":
			args = []string{"--getopenfilename", start}
		case "save":
			args = []string{"--getsavefilename", start}
		}
		if patterns != "" && kind != "folder" {
			args = append(args, patterns+"|"+fname)
		}
		args = append(args, "--title", title)
	}
	out, err := exec.Command(tool, args...).Output()
	if err != nil { // canceled (exit status 1)
		return ""
	}
	return strings.TrimRight(string(out), "\r\n")
}
