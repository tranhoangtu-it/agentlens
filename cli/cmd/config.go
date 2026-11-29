// config.go — agentlens config set / config show commands
package cmd

import (
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"
	"github.com/tranhoangtu-it/agentlens/cli/internal/output"
)

var configShowJSON bool

var configCmd = &cobra.Command{
	Use:   "config",
	Short: "Manage CLI configuration (endpoint, api-key)",
}

var configSetCmd = &cobra.Command{
	Use:   "set <key> <value>",
	Short: "Set a configuration value",
	Long: `Set a configuration key to a value.

Supported keys:
  endpoint   Base URL of the AgentLens server (e.g. http://localhost:8000)
  api-key    API key for authentication`,
	Args: cobra.ExactArgs(2),
	RunE: runConfigSet,
}

var configShowCmd = &cobra.Command{
	Use:   "show",
	Short: "Display current configuration",
	Args:  cobra.NoArgs,
	RunE:  runConfigShow,
}

func init() {
	configShowCmd.Flags().BoolVar(&configShowJSON, "json", false, "Output configuration as JSON (with masked API key)")
	configCmd.AddCommand(configSetCmd)
	configCmd.AddCommand(configShowCmd)
}

func runConfigSet(cmd *cobra.Command, args []string) error {
	key, value := args[0], args[1]

	cfg, err := loadConfig()
	if err != nil {
		return err
	}

	switch key {
	case "endpoint":
		cfg.Endpoint = value
	case "api-key":
		cfg.APIKey = value
	default:
		return fmt.Errorf("unknown config key %q — valid keys: endpoint, api-key", key)
	}

	if err := saveConfig(cfg); err != nil {
		return err
	}

	displayVal := value
	if key == "api-key" && len(value) > 8 {
		displayVal = value[:4] + "****" + value[len(value)-4:]
	} else if key == "api-key" {
		displayVal = "****"
	}
	fmt.Fprintf(os.Stdout, "Config updated: %s = %s\n", key, displayVal)
	return nil
}

func runConfigShow(cmd *cobra.Command, args []string) error {
	return writeConfigShow(os.Stdout, configShowJSON)
}

func maskAPIKey(key string) string {
	if key == "" {
		return "(not set)"
	}
	if len(key) > 8 {
		return key[:4] + "****" + key[len(key)-4:]
	}
	return "****"
}

func writeConfigShow(w io.Writer, asJSON bool) error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}

	maskedKey := maskAPIKey(cfg.APIKey)
	if asJSON {
		out := &output.Writer{Out: w, Err: os.Stderr}
		return out.PrintJSON(map[string]interface{}{
			"endpoint":       cfg.Endpoint,
			"api_key_set":    cfg.APIKey != "",
			"api_key_masked": maskedKey,
		})
	}

	endpoint := cfg.Endpoint
	if endpoint == "" {
		endpoint = "(not set)"
	}

	fmt.Fprintf(w, "endpoint : %s\n", endpoint)
	fmt.Fprintf(w, "api-key  : %s\n", maskedKey)
	return nil
}
