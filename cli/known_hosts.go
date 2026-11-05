package cli

import (
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"

	"github.com/spf13/cobra"
)

// knownHostsPath returns the path to the effective user's known_hosts file
// (~/.ssh/known_hosts). When running under sudo, this uses root's home
// (/var/root/.ssh/known_hosts on macOS) instead of $HOME from the environment.
func knownHostsPath() (string, error) {
	uid := os.Geteuid()
	if uid >= 0 {
		u, err := user.LookupId(strconv.Itoa(uid))
		if err != nil {
			return "", fmt.Errorf("lookup effective user: %w", err)
		}
		return filepath.Join(u.HomeDir, ".ssh", "known_hosts"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("cannot determine home directory: %w", err)
	}
	return filepath.Join(home, ".ssh", "known_hosts"), nil
}

// knownHostsLockPath returns the path to the lock file for known_hosts (~/.ssh/known_hosts.lock).
func knownHostsLockPath() (string, error) {
	knownHosts, err := knownHostsPath()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(knownHosts), "known_hosts.lock"), nil
}

// withKnownHostsLock runs fn while holding an exclusive lock on known_hosts.lock.
func withKnownHostsLock(fn func() error) error {
	knownHosts, err := knownHostsPath()
	if err != nil {
		return err
	}
	lockPath, err := knownHostsLockPath()
	if err != nil {
		return err
	}
	sshDir := filepath.Dir(knownHosts)
	if err := os.MkdirAll(sshDir, 0700); err != nil {
		return fmt.Errorf("create %s: %w", sshDir, err)
	}
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return fmt.Errorf("open lock file %s: %w", lockPath, err)
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return fmt.Errorf("lock %s: %w", lockPath, err)
	}
	defer syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return fn()
}

// lineMatchesHost reports whether a known_hosts line's host field matches hostSpec.
// The first field can be "host", "host1,host2", or "[host]:port".
func lineMatchesHost(line, hostSpec string) bool {
	line = strings.TrimSpace(line)
	if line == "" {
		return false
	}
	firstSpace := strings.Index(line, " ")
	if firstSpace <= 0 {
		return false
	}
	hostnames := line[:firstSpace]
	if hostnames == hostSpec {
		return true
	}
	for _, part := range strings.Split(hostnames, ",") {
		if strings.TrimSpace(part) == hostSpec {
			return true
		}
	}
	return false
}

// refreshHostKeys removes any existing key for host:port from known_hosts,
// runs ssh-keyscan for that host:port, and atomically writes the updated file.
func refreshHostKeys(jumpHost, jumpPort string) error {
	hostSpec := jumpHost
	if jumpPort != "22" {
		hostSpec = "[" + jumpHost + "]:" + jumpPort
	}

	// Fetch current key(s) first (no file I/O)
	fmt.Printf("ssh-man: ssh-keyscan -p %s %s\n", jumpPort, jumpHost)
	keyscan := exec.Command("ssh-keyscan", "-p", jumpPort, jumpHost)
	keyscan.Stdin = nil
	newKeys, err := keyscan.CombinedOutput()
	if err != nil {
		return fmt.Errorf("ssh-keyscan %s: %w\n%s", jumpHost, err, newKeys)
	}
	if len(newKeys) == 0 {
		return fmt.Errorf("ssh-keyscan returned no keys for %s", jumpHost)
	}

	return withKnownHostsLock(func() error {
		knownHosts, err := knownHostsPath()
		if err != nil {
			return err
		}

		// Read current content (empty if missing)
		data, err := os.ReadFile(knownHosts)
		if err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("read %s: %w", knownHosts, err)
		}
		if os.IsNotExist(err) {
			data = nil
		}

		lines := strings.Split(string(data), "\n")
		hasTrailingNewline := len(data) > 0 && data[len(data)-1] == '\n'
		if hasTrailingNewline && len(lines) > 0 && lines[len(lines)-1] == "" {
			// keep empty final element for Join
		} else if !hasTrailingNewline && len(lines) == 1 && lines[0] == "" {
			lines = nil
		}

		// Remove lines matching this host:port
		var kept []string
		for _, line := range lines {
			if !lineMatchesHost(line, hostSpec) {
				kept = append(kept, line)
			}
		}

		// Append new keys (ssh-keyscan output may be multiple lines, trim one trailing newline when appending)
		newKeysStr := strings.TrimSuffix(string(newKeys), "\n")
		kept = append(kept, strings.Split(newKeysStr, "\n")...)

		out := strings.Join(kept, "\n")
		if len(kept) > 0 {
			out += "\n"
		}

		// Atomic write: temp in same directory then rename
		tmpPath := knownHosts + ".tmp"
		if err := os.WriteFile(tmpPath, []byte(out), 0644); err != nil {
			return fmt.Errorf("write %s: %w", tmpPath, err)
		}
		defer os.Remove(tmpPath) // clean up on failure path
		if err := os.Rename(tmpPath, knownHosts); err != nil {
			return fmt.Errorf("rename %s -> %s: %w", tmpPath, knownHosts, err)
		}
		fmt.Printf("ssh-man: updated %s\n", knownHosts)
		return nil
	})
}

var knownHostsCmd = &cobra.Command{
	Use:   "known-hosts",
	Short: "Manage SSH known_hosts file",
}

var knownHostsRmCmd = &cobra.Command{
	Use:   "rm [line...]",
	Short: "Remove lines by 1-based line number",
	Long:  "Remove one or more lines from ~/.ssh/known_hosts by line number. Line numbers are 1-based. Lines are removed in descending order so indices remain valid.",
	Args:  cobra.MinimumNArgs(1),
	RunE:  runKnownHostsRm,
}

var refreshKeysPort string

var knownHostsRefreshKeysCmd = &cobra.Command{
	Use:   "refresh-keys <host:port> [host:port...]",
	Short: "Refresh known_hosts key(s) for one or more hosts",
	Long:  "Remove any existing key for each host:port from known_hosts, run ssh-keyscan, and append the current key(s). Each argument must be host:port or [host]:port for IPv6. Example: refresh-keys github.com:22 git.thenewentity.com:2200",
	Args:  cobra.MinimumNArgs(1),
	RunE:  runKnownHostsRefreshKeys,
}

func init() {
	rootCmd.AddCommand(knownHostsCmd)
	knownHostsCmd.AddCommand(knownHostsRmCmd)
	knownHostsCmd.AddCommand(knownHostsRefreshKeysCmd)
	knownHostsRefreshKeysCmd.Flags().StringVar(&refreshKeysPort, "port", "22", "default SSH port when host has no port in the argument")
}

// parseHostPort parses host:port or [host]:port (IPv6). If no port is present, defaultPort is used.
func parseHostPort(s, defaultPort string) (host, port string, err error) {
	if s == "" {
		return "", "", fmt.Errorf("empty host:port")
	}
	if strings.HasPrefix(s, "[") {
		closeBracket := strings.Index(s, "]:")
		if closeBracket == -1 {
			return "", "", fmt.Errorf("invalid [host]:port format: %q", s)
		}
		host = s[1:closeBracket]
		port = s[closeBracket+2:]
		if host == "" || port == "" {
			return "", "", fmt.Errorf("invalid [host]:port format: %q", s)
		}
		return host, port, nil
	}
	lastColon := strings.LastIndex(s, ":")
	if lastColon == -1 {
		return s, defaultPort, nil
	}
	host = s[:lastColon]
	port = s[lastColon+1:]
	if host == "" || port == "" {
		return "", "", fmt.Errorf("invalid host:port format: %q", s)
	}
	return host, port, nil
}

func runKnownHostsRefreshKeys(cmd *cobra.Command, args []string) error {
	defaultPort := refreshKeysPort
	if defaultPort == "" {
		defaultPort = "22"
	}
	for _, arg := range args {
		host, port, err := parseHostPort(arg, defaultPort)
		if err != nil {
			return err
		}
		if err := refreshHostKeys(host, port); err != nil {
			return err
		}
	}
	return nil
}

func runKnownHostsRm(cmd *cobra.Command, args []string) error {
	lineNums, err := parseLineNumbers(args)
	if err != nil {
		return err
	}

	return withKnownHostsLock(func() error {
		path, err := knownHostsPath()
		if err != nil {
			return err
		}

		data, err := os.ReadFile(path)
		if err != nil {
			if os.IsNotExist(err) {
				return fmt.Errorf("known_hosts file not found: %s", path)
			}
			return fmt.Errorf("reading %s: %w", path, err)
		}

		lines := strings.Split(string(data), "\n")
		// If file ends with newline, Split leaves an empty final element; preserve that for write.
		hasTrailingNewline := len(data) > 0 && data[len(data)-1] == '\n'
		if hasTrailingNewline && len(lines) > 0 && lines[len(lines)-1] == "" {
			// Keep the empty string so Join gives trailing newline
		} else if !hasTrailingNewline && len(lines) == 1 && lines[0] == "" {
			lines = nil // empty file
		}

		numLines := len(lines)
		for _, n := range lineNums {
			if n < 1 || n > numLines {
				return fmt.Errorf("line %d is out of range (file has %d lines)", n, numLines)
			}
		}

		// Remove lines in descending order (so indices stay valid).
		removed := make(map[int]bool)
		for _, n := range lineNums {
			removed[n-1] = true
		}
		newLines := make([]string, 0, numLines-len(lineNums))
		for i, line := range lines {
			if !removed[i] {
				newLines = append(newLines, line)
			}
		}

		out := strings.Join(newLines, "\n")
		if hasTrailingNewline || len(newLines) > 0 {
			out += "\n"
		}

		tmpPath := path + ".tmp"
		if err := os.WriteFile(tmpPath, []byte(out), 0644); err != nil {
			return fmt.Errorf("writing %s: %w", tmpPath, err)
		}
		defer os.Remove(tmpPath)
		if err := os.Rename(tmpPath, path); err != nil {
			return fmt.Errorf("rename %s -> %s: %w", tmpPath, path, err)
		}
		return nil
	})
}

// parseLineNumbers parses args as 1-based line numbers, deduplicates, and sorts descending.
func parseLineNumbers(args []string) ([]int, error) {
	seen := make(map[int]bool)
	var nums []int
	for _, a := range args {
		n, err := strconv.Atoi(a)
		if err != nil {
			return nil, fmt.Errorf("invalid line number %q: %w", a, err)
		}
		if n < 1 {
			return nil, fmt.Errorf("line number must be >= 1, got %d", n)
		}
		if !seen[n] {
			seen[n] = true
			nums = append(nums, n)
		}
	}
	sort.Sort(sort.Reverse(sort.IntSlice(nums)))
	return nums, nil
}
