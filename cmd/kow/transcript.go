package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/DianaMorpho/kowalski/internal/component/botmux"
	"github.com/DianaMorpho/kowalski/internal/model"
)

var transcriptCmd = &cobra.Command{
	Use:   "transcript <path>",
	Short: "Print the title and messages found in a session transcript as JSON",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		file, err := os.Open(args[0])
		if err != nil {
			return fmt.Errorf("open transcript: %w", err)
		}
		defer file.Close()

		headless, _ := cmd.Flags().GetBool("headless")
		parsed, offset, err := botmux.ParseTranscript(file, headless)
		if err != nil {
			return fmt.Errorf("parse transcript: %w", err)
		}
		result := struct {
			*model.Transcript
			Offset int64 `json:"offset"`
		}{parsed, offset}
		data, err := json.MarshalIndent(result, "", "  ")
		if err != nil {
			return fmt.Errorf("encode result: %w", err)
		}
		fmt.Fprintln(cmd.OutOrStdout(), string(data))
		return nil
	},
}

func init() {
	transcriptCmd.Flags().Bool("headless", false, "read the transcript of a session botmux runs headless, whose final answers are not botmux sends")
	rootCmd.AddCommand(transcriptCmd)
}
