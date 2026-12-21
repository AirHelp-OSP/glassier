package main

import (
	"github.com/spf13/cobra"
	"glassier/internal/app"
)

var serveCmd = &cobra.Command{
	Use:   "serve",
	Short: "Start the Glassier server",
	RunE: func(cmd *cobra.Command, args []string) error {
		app.New(version).Run()
		return nil
	},
}

func init() {
	rootCmd.AddCommand(serveCmd)
}
