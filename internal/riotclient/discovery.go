package riotclient

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// ErrLCUNotFound is returned when no running League Client lockfile or process credentials can be discovered.
var ErrLCUNotFound = errors.New("lcu client not found")

// LCUAuth holds the loopback credentials required to talk to a local League Client Update (LCU) instance.
type LCUAuth struct {
	ProcessName  string `json:"processName"`
	PID          int    `json:"pid"`
	Port         int    `json:"port"`
	Token        string `json:"token"`
	Protocol     string `json:"protocol"`
	BaseURL      string `json:"baseUrl"`
	Source       string `json:"source"` // "lockfile" | "cmdline"
	LockfilePath string `json:"lockfilePath,omitempty"`
	InstallDir   string `json:"installDir,omitempty"`
}

var (
	reAppPort   = regexp.MustCompile(`--app-port=(\d+)`)
	reAuthToken = regexp.MustCompile(`--remoting-auth-token=([^\s"']+)`)
	reAppPID    = regexp.MustCompile(`--app-pid=(\d+)`)
	reInstallD  = regexp.MustCompile(`(?:"--install-directory=([^"]+)"|--install-directory=(?:"([^"]+)"|'([^']+)'|([^\s"']+)))`)
)

// ParseLockfile parses a League Client lockfile string of the form:
//
//	process:pid:port:token:protocol
func ParseLockfile(content string) (*LCUAuth, error) {
	cleaned := strings.TrimPrefix(strings.TrimSpace(content), "\ufeff")
	// Lockfile is a single colon-delimited line; ignore trailing blank lines if present.
	if idx := strings.IndexAny(cleaned, "\r\n"); idx >= 0 {
		cleaned = strings.TrimSpace(cleaned[:idx])
	}
	if cleaned == "" {
		return nil, errors.New("empty lockfile content")
	}

	parts := strings.Split(cleaned, ":")
	if len(parts) != 5 {
		return nil, fmt.Errorf("invalid lockfile format: expected 5 fields, got %d", len(parts))
	}

	processName := strings.TrimSpace(parts[0])
	pid, err := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err != nil || pid <= 0 {
		return nil, fmt.Errorf("invalid lockfile pid %q", parts[1])
	}
	port, err := strconv.Atoi(strings.TrimSpace(parts[2]))
	if err != nil || port <= 0 || port > 65535 {
		return nil, fmt.Errorf("invalid lockfile port %q", parts[2])
	}
	token := strings.TrimSpace(parts[3])
	if token == "" {
		return nil, errors.New("invalid lockfile: empty auth token")
	}
	protocol := strings.ToLower(strings.TrimSpace(parts[4]))
	if protocol != "https" && protocol != "http" {
		return nil, fmt.Errorf("invalid lockfile protocol %q", parts[4])
	}

	return &LCUAuth{
		ProcessName: processName,
		PID:         pid,
		Port:        port,
		Token:       token,
		Protocol:    protocol,
		BaseURL:     fmt.Sprintf("%s://127.0.0.1:%d", protocol, port),
		Source:      "lockfile",
	}, nil
}

// ParseCommandLineAuth extracts LCU port and remoting auth token from a LeagueClientUx command line.
func ParseCommandLineAuth(cmdline string) (*LCUAuth, error) {
	portMatch := reAppPort.FindStringSubmatch(cmdline)
	if len(portMatch) < 2 {
		return nil, errors.New("missing --app-port in command line")
	}
	port, err := strconv.Atoi(portMatch[1])
	if err != nil || port <= 0 || port > 65535 {
		return nil, fmt.Errorf("invalid --app-port %q", portMatch[1])
	}

	tokenMatch := reAuthToken.FindStringSubmatch(cmdline)
	if len(tokenMatch) < 2 || strings.TrimSpace(tokenMatch[1]) == "" {
		return nil, errors.New("missing --remoting-auth-token in command line")
	}
	token := strings.TrimSpace(tokenMatch[1])

	pid := 0
	if pidMatch := reAppPID.FindStringSubmatch(cmdline); len(pidMatch) >= 2 {
		if parsed, convErr := strconv.Atoi(pidMatch[1]); convErr == nil && parsed > 0 {
			pid = parsed
		}
	}

	installDir := ""
	if dirMatch := reInstallD.FindStringSubmatch(cmdline); len(dirMatch) >= 5 {
		for _, candidate := range dirMatch[1:5] {
			if candidate != "" {
				installDir = candidate
				break
			}
		}
	}

	procName := "LeagueClientUx"
	if strings.Contains(strings.ToLower(cmdline), "leagueclientux.exe") {
		procName = "LeagueClientUx.exe"
	}

	return &LCUAuth{
		ProcessName: procName,
		PID:         pid,
		Port:        port,
		Token:       token,
		Protocol:    "https",
		BaseURL:     fmt.Sprintf("https://127.0.0.1:%d", port),
		Source:      "cmdline",
		InstallDir:  installDir,
	}, nil
}

// DefaultLockfilePaths returns candidate League Client lockfile paths for the current OS.
// Users may also override discovery with the RIFTSENSEI_LCU_LOCKFILE environment variable.
func DefaultLockfilePaths() []string {
	var paths []string
	if envPath := strings.TrimSpace(os.Getenv("RIFTSENSEI_LCU_LOCKFILE")); envPath != "" {
		paths = append(paths, envPath)
	}

	switch runtime.GOOS {
	case "windows":
		drives := []string{"C:", "D:", "E:", "F:"}
		for _, d := range drives {
			paths = append(paths,
				d+`\Riot Games\League of Legends\lockfile`,
				d+`\WeGameApps\英雄联盟\LeagueClient\lockfile`,
				d+`\WeGameApps\League of Legends\LeagueClient\lockfile`,
				d+`\Program Files\Tencent\英雄联盟\LeagueClient\lockfile`,
				d+`\Program Files (x86)\WeGame\apps\英雄联盟\LeagueClient\lockfile`,
				d+`\LOL\LeagueClient\lockfile`,
				d+`\Games\League of Legends\lockfile`,
			)
		}
	case "darwin":
		paths = append(paths,
			"/Applications/League of Legends.app/Contents/LoL/lockfile",
		)
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			paths = append(paths,
				filepath.Join(home, "Applications/League of Legends.app/Contents/LoL/lockfile"),
			)
		}
	default:
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			paths = append(paths,
				filepath.Join(home, "Games/league-of-legends/drive_c/Riot Games/League of Legends/lockfile"),
			)
		}
	}
	return paths
}

// DiscoverLCU locates a running League Client using lockfile discovery across default OS paths,
// falling back on Windows to PowerShell/CIM inspection of LeagueClientUx.exe command-line flags.
// Returns ErrLCUNotFound cleanly when the game client is offline.
func DiscoverLCU() (*LCUAuth, error) {
	return DiscoverLCUWithCustomDir("")
}

// DiscoverLCUWithCustomDir checks optional user-configured install directories first before scanning
// default OS paths and Windows process command-line flags.
func DiscoverLCUWithCustomDir(customInstallDir string) (*LCUAuth, error) {
	var paths []string
	if custom := strings.TrimSpace(customInstallDir); custom != "" {
		if strings.HasSuffix(strings.ToLower(custom), "lockfile") {
			paths = append(paths, custom)
		} else {
			paths = append(paths,
				filepath.Join(custom, "lockfile"),
				filepath.Join(custom, "LeagueClient", "lockfile"),
			)
		}
	}
	paths = append(paths, DefaultLockfilePaths()...)
	if auth, err := DiscoverLCUWithPaths(paths); err == nil {
		return auth, nil
	}

	if runtime.GOOS == "windows" {
		if auth, err := discoverWindowsCmdLine(4 * time.Second); err == nil {
			return auth, nil
		}
	}

	return nil, ErrLCUNotFound
}

// DiscoverLCUWithPaths scans the given lockfile paths and returns the first valid LCUAuth found.
func DiscoverLCUWithPaths(paths []string) (*LCUAuth, error) {
	for _, p := range paths {
		if p == "" {
			continue
		}
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		auth, err := ParseLockfile(string(data))
		if err != nil {
			continue
		}
		auth.LockfilePath = p
		auth.InstallDir = filepath.Dir(p)
		return auth, nil
	}
	return nil, ErrLCUNotFound
}

// discoverWindowsCmdLine inspects LeagueClientUx.exe via PowerShell Get-CimInstance.
// Pure stdlib exec with zero CGO so it compiles cleanly on both darwin and windows.
func discoverWindowsCmdLine(timeout time.Duration) (*LCUAuth, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	psScript := `$p = Get-CimInstance Win32_Process -Filter "Name='LeagueClientUx.exe'" | Select-Object -First 1 -ExpandProperty CommandLine; if ($p) { Write-Output $p }`
	cmd := exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", psScript)
	out, err := cmd.Output()
	if err != nil {
		return nil, ErrLCUNotFound
	}
	cmdline := strings.TrimSpace(string(out))
	if cmdline == "" {
		return nil, ErrLCUNotFound
	}
	return ParseCommandLineAuth(cmdline)
}
