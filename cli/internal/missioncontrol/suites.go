package missioncontrol

import (
	"fmt"
	"sort"
	"strings"

	"dawn.local/dawn/runner/runner-core/runnerapi"
	tea "github.com/charmbracelet/bubbletea"
)

func (m *model) updateSuiteIndex() {
	m.suiteByCase = make(map[string]string)
	for _, item := range m.snapshot.Run.Bundle.ResolvedSnapshot.Cases {
		m.suiteByCase[item.CaseID] = item.SuiteName
	}
	for _, item := range m.allInstances {
		if item.Instance.Case.SuiteName != "" {
			m.suiteByCase[item.Instance.Case.CaseID] = item.Instance.Case.SuiteName
		}
	}
	m.suiteOrder = nil
	m.suiteOrder = m.suiteNames()
	m.suiteNumbers = make(map[string]int, len(m.suiteOrder))
	for i, name := range m.suiteOrder {
		m.suiteNumbers[name] = i
	}
}

func (m *model) suiteNames() []string {
	if m.suiteOrder != nil {
		return m.suiteOrder
	}
	seen := make(map[string]bool)
	for _, instance := range m.allInstances {
		name := m.suiteByCase[instance.Instance.Case.CaseID]
		if name != "" {
			seen[name] = true
		}
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	return append([]string{""}, names...)
}

func (m *model) filterSuiteInstances() {
	if m.selectedSuite == "" {
		m.snapshot.Instances = m.allInstances
		return
	}
	filtered := make([]runnerapi.InstanceSnapshot, 0)
	for _, instance := range m.allInstances {
		if m.suiteByCase[instance.Instance.Case.CaseID] == m.selectedSuite {
			filtered = append(filtered, instance)
		}
	}
	m.snapshot.Instances = filtered
}

func (m *model) cycleSuite(delta int) tea.Cmd {
	names := m.suiteNames()
	index := 0
	for i, name := range names {
		if name == m.selectedSuite {
			index = i
			break
		}
	}
	m.selectedSuite = names[(index+delta+len(names))%len(names)]
	m.filterSuiteInstances()
	m.selectedIdx, m.instancesOffset = 0, 0
	m.autoStateSelect = true
	return m.maybeLoadSelectedLog()
}

func (m *model) suiteTitle() string {
	name := m.selectedSuite
	if name == "" {
		name = "All suites"
	}
	if m.selectedSuite != "" {
		name = fmt.Sprintf("[%d] %s", m.suiteNumbers[name], name)
	}
	return displayText(name) + "  [ / ]"
}

func (m *model) suiteProgress() string {
	done := 0
	for _, instance := range m.snapshot.Instances {
		if instance.Instance.State.IsTerminal() {
			done++
		}
	}
	total := len(m.snapshot.Instances)
	return fmt.Sprintf("%s %d/%d done", progressBar(done, total, 8), done, total)
}

func progressBar(done, total, width int) string {
	filled := 0
	if total > 0 {
		filled = minInt(width, maxInt(0, done*width/total))
	}
	return primaryStyle.Render(strings.Repeat("━", filled)) + mutedStyle.Render(strings.Repeat("─", width-filled))
}
