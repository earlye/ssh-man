package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
)

var (
	tunnelListen      string
	tunnelTarget      string
	tunnelJump        string
	tunnelID          string
	tunnelRefreshKeys bool
)

var tunnelCmd = &cobra.Command{
	Use:   "tunnel",
	Short: "Create SSH local port forward via jump host",
	Long:  "Run ssh -N -L listen:target through a jump host. Use --refresh-keys to update known_hosts with the jump host's current key before connecting.",
	RunE:  runTunnel,
}

func init() {
	rootCmd.AddCommand(tunnelCmd)
	tunnelCmd.Flags().StringVar(&tunnelListen, "listen", "", "listen address (host:port)")
	tunnelCmd.Flags().StringVar(&tunnelTarget, "target", "", "target address (host:port)")
	tunnelCmd.Flags().StringVar(&tunnelJump, "jump", "", "jump host (user@host:port)")
	tunnelCmd.Flags().StringVar(&tunnelID, "id", "", "path to PEM private key")
	tunnelCmd.Flags().BoolVar(&tunnelRefreshKeys, "refresh-keys", false, "update known_hosts with jump host key before connecting")
	_ = tunnelCmd.MarkFlagRequired("listen")
	_ = tunnelCmd.MarkFlagRequired("target")
	_ = tunnelCmd.MarkFlagRequired("jump")
	_ = tunnelCmd.MarkFlagRequired("id")
}

func runTunnel(cmd *cobra.Command, args []string) error {
	jumpUser, jumpHost, jumpPort, err := parseJump(tunnelJump)
	if err != nil {
		return err
	}
	if tunnelListen == "" || !strings.Contains(tunnelListen, ":") {
		return fmt.Errorf("--listen must be host:port")
	}
	if tunnelTarget == "" || !strings.Contains(tunnelTarget, ":") {
		return fmt.Errorf("--target must be host:port")
	}
	keyPath, err := filepath.Abs(tunnelID)
	if err != nil {
		return fmt.Errorf("resolve key path: %w", err)
	}
	info, err := os.Stat(keyPath)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("key file not found: %s", keyPath)
		}
		return fmt.Errorf("key file: %w", err)
	}
	if info.Mode().Perm() != 0600 {
		return fmt.Errorf("key file must have mode 0600 (got %s); run: chmod 600 %s", info.Mode().Perm(), keyPath)
	}

	if tunnelRefreshKeys {
		if err := refreshHostKeys(jumpHost, jumpPort); err != nil {
			return err
		}
	}

	sshArgs := []string{
		"-N",
		"-L", tunnelListen + ":" + tunnelTarget,
		"-p", jumpPort,
		"-i", keyPath,
		jumpUser + "@" + jumpHost,
	}
	fmt.Printf("ssh-man: ssh %s\n", strings.Join(sshArgs, " "))
	c := exec.Command("ssh", sshArgs...)
	c.Stdin = os.Stdin
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	if err := c.Run(); err != nil {
		return fmt.Errorf("ssh: %w", err)
	}
	return nil
}

func parseJump(j string) (user, host, port string, err error) {
	if j == "" {
		return "", "", "", fmt.Errorf("--jump is required (format: user@host:port)")
	}
	at := strings.LastIndex(j, "@")
	if at <= 0 || at == len(j)-1 {
		return "", "", "", fmt.Errorf("--jump must be user@host:port")
	}
	user = j[:at]
	rest := j[at+1:]
	colon := strings.LastIndex(rest, ":")
	if colon <= 0 || colon == len(rest)-1 {
		return "", "", "", fmt.Errorf("--jump must be user@host:port")
	}
	host = rest[:colon]
	port = rest[colon+1:]
	if user == "" || host == "" || port == "" {
		return "", "", "", fmt.Errorf("--jump must be user@host:port")
	}
	return user, host, port, nil
}
