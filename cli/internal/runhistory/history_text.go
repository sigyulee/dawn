package runhistory

import (
	"fmt"
	"io"
	"strconv"
)

func WriteHistoryText(writer io.Writer, history History) error {
	if _, err := fmt.Fprintln(writer, "RUN_ID\tCREATED_AT\tSTATE\tGRADED/SCHEDULED\tPROPORTION\tMODEL\tEFFORT\tNAME\tPATH"); err != nil {
		return fmt.Errorf("write history header: %w", err)
	}
	for _, run := range history.Runs {
		proportion := "N/A"
		if run.Success.Proportion != nil {
			proportion = strconv.FormatFloat(*run.Success.Proportion, 'f', 6, 64)
		}
		if _, err := fmt.Fprintf(writer, "%s\t%s\t%s\t%d/%d\t%s\t%s\t%s\t%s\t%s\n",
			run.ID, run.CreatedAt.Format("2006-01-02T15:04:05Z07:00"), run.State,
			run.Grades.Graded, run.Grades.Scheduled, proportion, strconv.Quote(run.Requested.Model),
			strconv.Quote(run.Requested.Effort), strconv.Quote(run.Name), strconv.Quote(run.Path)); err != nil {
			return fmt.Errorf("write history run: %w", err)
		}
	}
	for _, failure := range history.Errors {
		if _, err := fmt.Fprintf(writer, "ERROR\t%s\t%s\t%s\n", failure.Kind, strconv.Quote(failure.Path), strconv.Quote(failure.Message)); err != nil {
			return fmt.Errorf("write history error: %w", err)
		}
	}
	return nil
}
