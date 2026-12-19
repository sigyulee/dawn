package setup

import "time"

func elapsedMilliseconds(start, end time.Time) int64 {
	elapsed := end.Sub(start).Milliseconds()
	if elapsed < 0 {
		return 0
	}
	return elapsed
}
