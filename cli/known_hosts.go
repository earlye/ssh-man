package cli

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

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

// refreshHostKeys removes any existing key for host:port from known_hosts,
// runs ssh-keyscan for that host:port, and appends the result to known_hosts.
func refreshHostKeys(jumpHost, jumpPort string) error {
	knownHosts, err := knownHostsPath()
	if err != nil {
		return err
	}

	hostSpec := jumpHost
	if jumpPort != "22" {
		hostSpec = "[" + jumpHost + "]:" + jumpPort
	}

	// Remove existing key for this host:port (ignore only "host not in file")
	fmt.Printf("ssh-man: ssh-keygen -R %s\n", hostSpec)
	keygen := exec.Command("ssh-keygen", "-R", hostSpec)
	stderr, _ := keygen.StderrPipe()
	_ = keygen.Start()
	serr, _ := io.ReadAll(stderr)
	waitErr := keygen.Wait()
	if waitErr != nil {
		errStr := string(serr)
		if !strings.Contains(errStr, "not found") {
			return fmt.Errorf("ssh-keygen -R %s: %w\n%s", hostSpec, waitErr, errStr)
		}
	}

	// Fetch current key(s) and append to known_hosts
	fmt.Printf("ssh-man: ssh-keyscan -p %s %s\n", jumpPort, jumpHost)
	keyscan := exec.Command("ssh-keyscan", "-p", jumpPort, jumpHost)
	keyscan.Stdin = nil
	out, err := keyscan.CombinedOutput()
	if err != nil {
		return fmt.Errorf("ssh-keyscan %s: %w\n%s", jumpHost, err, out)
	}
	if len(out) == 0 {
		return fmt.Errorf("ssh-keyscan returned no keys for %s", jumpHost)
	}
	fmt.Printf("ssh-man: appending to %s\n", knownHosts)
	f, err := os.OpenFile(knownHosts, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return fmt.Errorf("open %s: %w", knownHosts, err)
	}
	defer f.Close()
	if _, err := f.Write(out); err != nil {
		return fmt.Errorf("append to %s: %w", knownHosts, err)
	}
	return nil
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
	if err := os.WriteFile(path, []byte(out), 0644); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	return nil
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
