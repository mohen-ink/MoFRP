package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"

	"mofrp/internal/client"
	"mofrp/pkg/crypto"
)

func main() {
	if len(os.Args) < 2 {
		runHeadless(os.Args[1:])
		return
	}

	switch os.Args[1] {
	case "login":
		cmdLogin(os.Args[2:])
	case "run":
		runHeadless(os.Args[2:])
	case "status":
		cmdStatus(os.Args[2:])
	case "logout":
		cmdLogout(os.Args[2:])
	case "update":
		cmdUpdate(os.Args[2:])
	case "version":
		fmt.Printf("mofrp-client %s\n", client.ClientVersion)
	case "sidecar":
		cmdSidecar(os.Args[2:])
	default:
		if strings.HasPrefix(os.Args[1], "-") {
			runHeadless(os.Args[1:])
			return
		}
		fmt.Println("Usage: mofrp-client <login|run|status|logout|update|version|sidecar> [flags]")
		os.Exit(1)
	}
}

func cmdLogin(args []string) {
	fs := flag.NewFlagSet("login", flag.ExitOnError)
	code := fs.String("code", "", "One-click launch code generated from Master panel")
	master := fs.String("master", "http://127.0.0.1:7500", "Master server URL")
	user := fs.String("username", "", "Account username")
	pass := fs.String("password", "", "Account password (prompted if omitted)")
	device := fs.String("device", "", "Device display name")
	clientID := fs.Uint("client-id", 0, "Reuse existing client device ID")
	sessionPath := fs.String("session", client.DefaultSessionPath(), "Session storage path")
	_ = fs.Parse(args)

	var prevUID string
	if old, err := client.LoadSession(*sessionPath); err == nil {
		prevUID = old.DeviceUID
	}
	uid := client.LoadOrCreateDeviceUID(*sessionPath, prevUID)

	var (
		sess *client.Session
		err  error
	)
	if strings.TrimSpace(*code) != "" {
		sess, err = client.LoginWithLaunchCode(*code, *device, uid, *clientID)
	} else {
		reader := bufio.NewReader(os.Stdin)
		if *user == "" {
			fmt.Print("Username: ")
			line, _ := reader.ReadString('\n')
			*user = strings.TrimSpace(line)
		}
		if *pass == "" {
			fmt.Print("Password: ")
			if term.IsTerminal(int(os.Stdin.Fd())) {
				b, readErr := term.ReadPassword(int(os.Stdin.Fd()))
				fmt.Println()
				if readErr != nil {
					log.Fatalf("read password failed: %v", readErr)
				}
				*pass = string(b)
			} else {
				line, _ := reader.ReadString('\n')
				*pass = strings.TrimSpace(line)
			}
		}
		sess, err = client.LoginWithPassword(*master, *user, *pass, *device, uid, *clientID)
	}
	if err != nil {
		log.Fatalf("[client] login failed: %v", err)
	}
	if err := client.SaveSession(*sessionPath, sess); err != nil {
		log.Fatalf("[client] save session failed: %v", err)
	}
	fmt.Printf("Logged in successfully! user=%s device=#%d (%s)\nRun `mofrp-client run` to start tunnels.\n",
		sess.Username, sess.ClientID, sess.DeviceName)
}

func runHeadless(args []string) {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	code := fs.String("code", "", "Optional one-click launch code to login and start immediately")
	device := fs.String("device", "", "Optional device display name when using --code")
	sessionPath := fs.String("session", client.DefaultSessionPath(), "Session storage path")
	_ = fs.Parse(args)

	eng := client.NewEngine(*sessionPath)
	if strings.TrimSpace(*code) != "" {
		if _, err := eng.LoginWithCode(*code, *device, 0); err != nil {
			log.Fatalf("[client] launch-code login failed: %v", err)
		}
	} else {
		if !eng.HasSession() {
			log.Fatalf("[client] no session found at %s; run `mofrp-client login --code <LAUNCH_CODE>` first", *sessionPath)
		}
		eng.Start()
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	select {
	case <-sigCh:
		eng.Stop()
	case <-eng.Done():
		st := eng.State()
		if st.Displaced {
			log.Printf("[client] exiting: displaced by another instance of this device (%s)", st.DisplacedReason)
		} else if !st.LoggedIn {
			log.Printf("[client] exiting: device session was revoked by Master")
		}
		eng.Stop()
	}
}

func cmdStatus(args []string) {
	fs := flag.NewFlagSet("status", flag.ExitOnError)
	sessionPath := fs.String("session", client.DefaultSessionPath(), "Session storage path")
	_ = fs.Parse(args)

	sess, err := client.LoadSession(*sessionPath)
	if err != nil {
		fmt.Printf("Not logged in (%v)\n", err)
		return
	}
	fmt.Printf("Master: %s\nUser:   %s (%s)\nDevice: #%d %s (uid=%s)\n",
		sess.MasterURL, sess.Username, sess.Role, sess.ClientID, sess.DeviceName, sess.DeviceUID)
}

func cmdLogout(args []string) {
	fs := flag.NewFlagSet("logout", flag.ExitOnError)
	sessionPath := fs.String("session", client.DefaultSessionPath(), "Session storage path")
	_ = fs.Parse(args)
	if err := client.ClearSession(*sessionPath); err != nil {
		log.Fatalf("logout failed: %v", err)
	}
	fmt.Println("Logged out.")
}

func cmdUpdate(args []string) {
	fs := flag.NewFlagSet("update", flag.ExitOnError)
	checkOnly := fs.Bool("check", false, "Only check latest GitHub release without installing")
	tag := fs.String("tag", "", "Target release tag (default: latest)")
	repo := fs.String("repo", "", "Override GitHub repository (owner/repo)")
	mirror := fs.String("mirror", "", "GitHub mirror prefix URL")
	direct := fs.Bool("direct", false, "Disable GitHub mirror and connect directly")
	proxy := fs.String("proxy", "", "Optional HTTP/HTTPS/SOCKS5 proxy URL")
	sessionPath := fs.String("session", client.DefaultSessionPath(), "Session storage path")
	_ = fs.Parse(args)

	opts := client.UpdateOptions{
		Tag:          strings.TrimSpace(*tag),
		GitHubRepo:   strings.TrimSpace(*repo),
		GitHubMirror: strings.TrimSpace(*mirror),
		Mode:         "cli",
	}
	if *direct {
		f := false
		opts.UseGitHubMirror = &f
	} else if strings.TrimSpace(*mirror) != "" {
		t := true
		opts.UseGitHubMirror = &t
	}
	if strings.TrimSpace(*proxy) != "" {
		p := strings.TrimSpace(*proxy)
		opts.ProxyURL = &p
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()

	chk, err := client.CheckGitHubUpdate(ctx, *sessionPath, opts)
	if err != nil {
		log.Fatalf("[client] check update failed: %v", err)
	}
	fmt.Printf("Current version: %s\nLatest version:  %s\nRelease URL:     %s\n",
		chk.CurrentVersion, chk.LatestVersion, chk.ReleaseURL)

	if *checkOnly {
		if chk.HasUpdate {
			fmt.Println("New version available. Run `mofrp-client update` to upgrade.")
		} else {
			fmt.Println("Already up to date.")
		}
		return
	}

	if opts.Tag == "" && !chk.HasUpdate {
		fmt.Println("Already up to date.")
		return
	}
	if opts.Tag == "" {
		opts.Tag = chk.LatestVersion
	}

	lastStage := ""
	res, err := client.SelfUpdateCLI(ctx, *sessionPath, opts, func(p client.UpdateProgress) {
		if p.Stage != lastStage && p.Message != "" {
			fmt.Println("[client]", p.Message)
			lastStage = p.Stage
		}
	})
	if err != nil {
		log.Fatalf("[client] self-update failed: %v", err)
	}
	fmt.Printf("Updated successfully to %s (%s). Please restart mofrp-client.\n", res.Version, res.ReplacedPath)
}

// cmdSidecar runs mofrp-client as a managed Tauri v2 sidecar with an authenticated loopback IPC port.
// On startup, it reads a single-line JSON handshake or secret from stdin (or generates one),
// prints {"addr":"127.0.0.1:PORT","secret":"..."} to stdout, and exits cleanly when stdin closes.
func cmdSidecar(args []string) {
	fs := flag.NewFlagSet("sidecar", flag.ExitOnError)
	port := fs.Int("ipc-port", 0, "Loopback IPC port (0 = ephemeral)")
	sessionPath := fs.String("session", client.DefaultSessionPath(), "Session storage path")
	secretFlag := fs.String("ipc-secret", "", "Optional pre-shared IPC secret")
	_ = fs.Parse(args)

	secret := *secretFlag
	if secret == "" {
		secret = os.Getenv("MOFRP_IPC_SECRET")
	}
	if secret == "" {
		secret, _ = crypto.RandomHex(24)
	}

	eng := client.NewEngine(*sessionPath)
	if eng.HasSession() {
		eng.Start()
	}

	ipcSrv, err := client.StartIPCServer(eng, *port, secret)
	if err != nil {
		log.Fatalf("[sidecar] start ipc server failed: %v", err)
	}

	// Emit single-line machine-readable ready banner for Tauri Rust host
	ready, _ := json.Marshal(map[string]string{
		"event": "ready",
		"addr":  ipcSrv.Addr(),
		"token": secret,
	})
	fmt.Println(string(ready))

	// Exit automatically if parent Tauri process terminates (stdin EOF) or signal arrives
	exitCh := make(chan struct{})
	go func() {
		scanner := bufio.NewScanner(os.Stdin)
		for scanner.Scan() {
			// Ignore keepalive lines from parent
		}
		close(exitCh)
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case <-exitCh:
	case <-sigCh:
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = ipcSrv.Shutdown(ctx)
	eng.Stop()
}
