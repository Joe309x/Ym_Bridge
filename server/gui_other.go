//go:build !windows

package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"runtime"
)

// Non-Windows front-end (Linux/macOS, used for development and tests):
// console banner + the Arabic web page in the default browser. The
// Windows build uses the native GUI in gui_windows.go instead and
// never opens a browser.

func fatalStart(msg string) {
	log.Fatal(msg)
}

// openBrowser opens the local Ym_Bridge page in the default browser so
// the user never has to type the address.
func openBrowser(url string) {
	if os.Getenv("YMBRIDGE_NO_BROWSER") != "" || os.Getenv("TEXTBRIDGE_NO_BROWSER") != "" {
		return
	}
	var cmd *exec.Cmd
	if runtime.GOOS == "darwin" {
		cmd = exec.Command("open", url)
	} else {
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}

func runApp(app *App) {
	pageURL := fmt.Sprintf("http://localhost:%d", httpPort)
	fmt.Printf("Ym_Bridge %s is running.\n", Version)
	fmt.Println("Opening the app page in your browser:", pageURL)
	fmt.Println("Pairing code:", app.code)
	fmt.Println("Received files go to:", app.saveDir)
	fmt.Println("Network addresses (best first; the QR code carries all of them):")
	for i, c := range candidates() {
		mark := ""
		if i == 0 {
			mark = "  <- most likely"
		}
		fmt.Printf("  %s:%d  (%s)%s\n", c.IP, httpPort, c.Iface, mark)
	}
	fmt.Println("In the phone app tap the QR scan button and point it at the QR code on the page.")
	fmt.Println("Keep this window open. Close it to stop Ym_Bridge.")
	openBrowser(pageURL)
	select {} // server runs in its own goroutine
}
