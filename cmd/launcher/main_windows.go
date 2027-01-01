//go:build windows

package main

import (
	"net/http"
	"os"
	"os/exec"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const serviceName = "DEFINITECHNetworkSecurity"
const appURL = "http://127.0.0.1:8787"

var messageBox = windows.NewLazySystemDLL("user32.dll").NewProc("MessageBoxW")

func showError(message string) {
	text, _ := windows.UTF16PtrFromString(message)
	title, _ := windows.UTF16PtrFromString("DEFINITECH Network Security")
	_, _, _ = messageBox.Call(0, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(title)), 0x10)
}

func main() {
	_ = exec.Command("sc.exe", "start", serviceName).Run()
	client := &http.Client{Timeout: 1500 * time.Millisecond}
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := client.Get(appURL + "/api/health")
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 500 {
				if err := exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", appURL).Start(); err != nil {
					showError("Não foi possível abrir o navegador: " + err.Error())
					os.Exit(1)
				}
				return
			}
		}
		time.Sleep(750 * time.Millisecond)
	}
	showError("O serviço DEFINITECH Network Security não ficou disponível. Verifique se o PostgreSQL está ativo e se a conexão em ProgramData\\DEFINITECH\\Network Security\\config.json está correta.")
	os.Exit(1)
}
