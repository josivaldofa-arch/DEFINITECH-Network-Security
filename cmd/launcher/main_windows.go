//go:build windows

package main

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"time"
)

const serviceName = "DEFINITECHNetworkSecurity"
const appURL = "http://127.0.0.1:8787"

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
					fmt.Fprintln(os.Stderr, "Não foi possível abrir o navegador:", err)
					os.Exit(1)
				}
				return
			}
		}
		time.Sleep(750 * time.Millisecond)
	}
	fmt.Fprintln(os.Stderr, "O serviço DEFINITECH Network Security não ficou disponível. Verifique o serviço e a configuração do PostgreSQL em ProgramData.")
	os.Exit(1)
}
