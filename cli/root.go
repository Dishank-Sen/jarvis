package cli

import (
	"context"
	"github.com/spf13/cobra"
)

func Root(ctx context.Context) *cobra.Command{
	var rootCmd = &cobra.Command{
		Use: "jarvis",
		Short: "this is my AI assistant",
	}

	rootCmd.SetContext(ctx)

	// loop which register all the commands
	for _, cmd := range Registered{
		c := cmd()
		rootCmd.AddCommand(c)
	}

	return rootCmd
}