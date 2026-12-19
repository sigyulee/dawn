package runhistory

import (
	"encoding/json"
	"fmt"
	"io"
)

func WriteHistoryJSON(writer io.Writer, history History) error {
	if err := writeJSON(writer, history); err != nil {
		return fmt.Errorf("write run history JSON: %w", err)
	}
	return nil
}

func WriteComparisonJSON(writer io.Writer, comparison Comparison) error {
	if err := writeJSON(writer, comparison); err != nil {
		return fmt.Errorf("write run comparison JSON: %w", err)
	}
	return nil
}

func writeJSON(writer io.Writer, value any) error {
	encoder := json.NewEncoder(writer)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}
