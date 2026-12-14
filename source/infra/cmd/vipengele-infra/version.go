package main

import (
	"fmt"

	"github.com/spf13/cobra"
)

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the vipengele-infra version",
		Run: func(_ *cobra.Command, _ []string) {
			fmt.Printf("vipengele-infra v%s\n", version)
		},
	}
}
