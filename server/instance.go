package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// portBusyMessage is the only startup error joe should ever see for a
// busy port: plain Arabic, exact app name, no raw socket text. The
// already-running case covers an older Ym_Bridge build (from before
// single-instance support) still sitting in the tray; a second launch
// of this build never reaches here because acquireSingleInstance
// asks the running window to show itself and exits quietly.
func portBusyMessage(alreadyRunning bool) string {
	if alreadyRunning {
		return "Ym_Bridge شغال بالفعل في علبة النظام.\n" +
			"دوس على أيقونة Ym_Bridge جنب الساعة عشان تفتح النافذة، " +
			"أو كليك يمين عليها واختار «خروج» وبعدين شغّل النسخة دي تاني."
	}
	return fmt.Sprintf("Ym_Bridge ما قدرش يشتغل لأن بورت %d مستخدم من برنامج تاني.\n"+
		"اقفل البرنامج اللي مستخدم البورت وبعدين شغّل Ym_Bridge تاني.", httpPort)
}

// probeRunningYmBridge reports whether whatever holds our port looks
// like Ym_Bridge itself (its /info.json carries a pairing URL), as
// opposed to an unrelated program.
func probeRunningYmBridge() bool {
	return probeYmBridgeAt(fmt.Sprintf("http://127.0.0.1:%d/info.json", httpPort))
}

func probeYmBridgeAt(url string) bool {
	client := &http.Client{Timeout: 700 * time.Millisecond}
	resp, err := client.Get(url)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	var info struct {
		Pair string `json:"pair"`
		Code string `json:"code"`
		Port int    `json:"port"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&info); err != nil {
		return false
	}
	return info.Port == httpPort && info.Code != "" &&
		(strings.HasPrefix(info.Pair, "ymbridge://") ||
			strings.HasPrefix(info.Pair, "textbridge://"))
}
