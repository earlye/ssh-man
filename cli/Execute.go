package cli

// Execute runs the root command and returns 0 on success, 1 on error.
func Execute() int {
	if err := rootCmd.Execute(); err != nil {
		return 1
	}
	return 0
}
