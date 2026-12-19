package wizard

import "sort"

const (
	labelWidth   = 18
	bodyStartRow = 4
)

type formRowKind uint8

const (
	rowSection formRowKind = iota + 1
	rowField
	rowNotice
)

type formRow struct {
	kind formRowKind
	id   string
	text string
	path bool
}

type formLayout struct {
	rows       []formRow
	lines      [][]string
	prefixSums []int
}

func (m model) documentRows() []formRow {
	rows := []formRow{{kind: rowSection, text: "기본 설정"}}
	rows = appendFieldRows(rows, []string{"name", "auth", "credential"})
	rows = appendFieldRows(rows, m.suiteIDs)
	rows = appendFieldRows(rows, []string{"add-suite", "concurrency"})
	rows = append(rows, formRow{kind: rowSection, text: "저장 위치와 Docker"})
	rows = appendFieldRows(rows, []string{"output", "cache", "scratch", "archive", "volume", "docker", "target"})
	rows = append(rows, formRow{kind: rowSection, text: "실행 설정"})
	rows = appendFieldRows(rows, []string{"model", "effort", "samples", "timeout", "retry", "execution", "failfast", "profile", "codex-version", "agent-deadline", "input-stop", "output-stop", "total-stop"})
	rows = append(rows, formRow{kind: rowSection, text: "준비와 실행"})
	if m.confirmation != nil {
		rows = append(rows, formRow{kind: rowNotice, text: "다음 저장 폴더가 없습니다:"})
		for _, missing := range m.confirmation.missing {
			rows = append(rows, formRow{kind: rowNotice, text: m.safePathDisplay(missing.path), path: true})
		}
		if m.confirmation.err != "" {
			rows = append(rows, formRow{kind: rowNotice, text: "생성 실패: " + m.confirmation.err})
		}
		rows = append(rows, formRow{kind: rowField, id: "confirm"})
	}
	return appendFieldRows(rows, []string{"prepare", "start", "cancel"})
}

func appendFieldRows(rows []formRow, fields []string) []formRow {
	for _, field := range fields {
		rows = append(rows, formRow{kind: rowField, id: field})
	}
	return rows
}

func (m model) formLayout() formLayout {
	rows := m.documentRows()
	layout := formLayout{
		rows:       rows,
		lines:      make([][]string, 0, len(rows)),
		prefixSums: make([]int, 1, len(rows)+1),
	}
	for _, row := range rows {
		lines := m.rowLines(row)
		if len(lines) == 0 {
			lines = []string{""}
		}
		layout.lines = append(layout.lines, lines)
		layout.prefixSums = append(layout.prefixSums, layout.prefixSums[len(layout.prefixSums)-1]+len(lines))
	}
	return layout
}

func (layout formLayout) totalHeight() int {
	return layout.prefixSums[len(layout.prefixSums)-1]
}

func (layout formLayout) virtualY(row int) int {
	if row < 0 || row >= len(layout.rows) {
		return 0
	}
	return layout.prefixSums[row]
}

func (layout formLayout) rowHeight(row int) int {
	if row < 0 || row >= len(layout.rows) {
		return 1
	}
	return layout.prefixSums[row+1] - layout.prefixSums[row]
}

func (layout formLayout) rowAtY(y int) (row, line int, ok bool) {
	if y < 0 || y >= layout.totalHeight() || len(layout.rows) == 0 {
		return 0, 0, false
	}
	upper := sort.Search(len(layout.prefixSums), func(index int) bool {
		return layout.prefixSums[index] > y
	})
	row = max(0, upper-1)
	return row, y - layout.prefixSums[row], true
}

func (layout formLayout) rowForField(id string) int {
	for index, row := range layout.rows {
		if row.kind == rowField && row.id == id {
			return index
		}
	}
	return 0
}

func (m model) formWidth() int {
	return max(1, m.width-4)
}

func (m model) formHeight() int {
	return max(1, m.height-bodyStartRow-m.footerHeight())
}

func (m model) scrollOffset() int {
	layout := m.formLayout()
	fields := m.fields()
	if len(fields) == 0 {
		return 0
	}
	row := layout.rowForField(fields[max(0, min(m.focus, len(fields)-1))])
	start := layout.virtualY(row)
	height := layout.rowHeight(row)
	viewport := m.formHeight()
	if height >= viewport {
		return min(start, max(0, layout.totalHeight()-viewport))
	}
	offset := max(0, start+height-viewport)
	return min(offset, max(0, layout.totalHeight()-viewport))
}

func (m model) fieldAtScreenRow(screenRow int) (string, bool) {
	layout := m.formLayout()
	offset := m.scrollOffset()
	visualY := screenRow - bodyStartRow + offset
	row, _, ok := layout.rowAtY(visualY)
	if !ok || layout.rows[row].kind != rowField {
		return "", false
	}
	focusRow := layout.rowForField(m.fields()[m.focus])
	rowStart := layout.virtualY(row)
	rowEnd := rowStart + layout.rowHeight(row)
	if row != focusRow && (rowStart < offset || rowEnd > offset+m.formHeight()) {
		return "", false
	}
	return layout.rows[row].id, true
}
