package app

import (
	"fmt"
	"io"
	"strings"

	"dawn.local/dawn/cli/internal/compiler"
)

type compileProgressReporter interface {
	Update(progress compiler.CompileProgress)
	Finish(success bool)
}

func newCompileProgressReporter(stdout, stderr io.Writer, nonInteractive bool) compileProgressReporter {
	if nonInteractive {
		return newCompileProgressPrinter(stdout)
	}
	return newCompileProgressBar(stderr)
}

type compileProgressBar struct {
	out      io.Writer
	total    int
	done     int
	label    string
	rendered bool
}

func newCompileProgressBar(out io.Writer) *compileProgressBar {
	return &compileProgressBar{out: out}
}

func (p *compileProgressBar) Update(progress compiler.CompileProgress) {
	switch progress.Stage {
	case compiler.CompileStageCasesDiscovered:
		if progress.TotalCases > 0 {
			p.total = progress.TotalCases
		}
		if p.label == "" {
			p.label = "preparing cases"
		}
	case compiler.CompileStageCaseStart:
		if progress.TotalCases > 0 {
			p.total = progress.TotalCases
		}
		if progress.CaseID != "" {
			p.label = "case: " + progress.CaseID
		}
	case compiler.CompileStageCaseDone:
		if progress.TotalCases > 0 {
			p.total = progress.TotalCases
		}
		if progress.CompletedCases > p.done {
			p.done = progress.CompletedCases
		}
		if progress.CaseID != "" {
			p.label = "case done: " + progress.CaseID
		}
	case compiler.CompileStageComplete:
		if progress.TotalCases > 0 {
			p.total = progress.TotalCases
		}
		if p.total > 0 {
			p.done = p.total
		}
		p.label = "compilation complete"
	}
	p.render()
}

func (p *compileProgressBar) Finish(_ bool) {
	if !p.rendered {
		return
	}
	if p.total > 0 && p.done < p.total {
		p.done = p.total
		p.render()
	}
	_, _ = fmt.Fprintln(p.out)
}

func (p *compileProgressBar) render() {
	if p.out == nil || p.total <= 0 {
		return
	}
	const barWidth = 24
	done := p.done
	if done < 0 {
		done = 0
	}
	if done > p.total {
		done = p.total
	}
	filled := done * barWidth / p.total
	bar := strings.Repeat("=", filled) + strings.Repeat("-", barWidth-filled)
	label := strings.TrimSpace(p.label)
	if label == "" {
		label = "compiling"
	}
	_, _ = fmt.Fprintf(p.out, "\rCompiling suite [%s] %d/%d  %s", bar, done, p.total, label)
	p.rendered = true
}

type compileProgressPrinter struct {
	out        io.Writer
	total      int
	lastDone   int
	printedAny bool
}

func newCompileProgressPrinter(out io.Writer) *compileProgressPrinter {
	return &compileProgressPrinter{out: out}
}

func (p *compileProgressPrinter) Update(progress compiler.CompileProgress) {
	if p.out == nil {
		return
	}
	if progress.TotalCases > 0 {
		p.total = progress.TotalCases
	}
	switch progress.Stage {
	case compiler.CompileStageCasesDiscovered:
		if p.total > 0 {
			p.printProgress(0, false)
		}
	case compiler.CompileStageCaseDone:
		done := progress.CompletedCases
		if done < 0 {
			done = 0
		}
		if done == p.lastDone && p.printedAny {
			return
		}
		if done == p.total || done == 1 || done%10 == 0 {
			p.printProgress(done, false)
		}
	case compiler.CompileStageComplete:
		done := p.total
		if progress.CompletedCases > done {
			done = progress.CompletedCases
		}
		p.printProgress(done, true)
	}
}

func (p *compileProgressPrinter) Finish(_ bool) {}

func (p *compileProgressPrinter) printProgress(done int, complete bool) {
	if p.out == nil {
		return
	}
	if done < 0 {
		done = 0
	}
	if p.total > 0 && done > p.total {
		done = p.total
	}
	label := "[compile]"
	if complete {
		_, _ = fmt.Fprintf(p.out, "%s complete %d/%d cases\n", label, done, p.total)
		p.lastDone = done
		p.printedAny = true
		return
	}
	_, _ = fmt.Fprintf(p.out, "%s %d/%d cases\n", label, done, p.total)
	p.lastDone = done
	p.printedAny = true
}
