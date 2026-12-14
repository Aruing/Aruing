// compare 子命令：从 bench OUT 目录 + 场景规格产出理论 vs 实际对比表（零 LLM，零集群）
//
// aruing compare --bench <OUT> [--scenario-root scenarios/] [--csv <path>]
// 读 bench/diag/<scn>/records + judge JSON，对照 scenarios/<scn>/scenario.yaml，
// stdout 打 Markdown 表；--csv 时同时落盘 CSV

package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/Aruing/Aruing/internal/eval"
)

func runCompare(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("compare", flag.ContinueOnError)
	fs.SetOutput(stderr)
	bench := fs.String("bench", "", "bench OUT directory (required)")
	scenarioRoot := fs.String("scenario-root", "scenarios", "directory holding kind scenarios")
	csvPath := fs.String("csv", "", "also write CSV to this path (optional)")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: aruing compare --bench <OUT> [--scenario-root scenarios/] [--csv <path>]")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Compare theory difficulty values (scenario.yaml) against bench actual values")
		fmt.Fprintln(stderr, "(RunRecords + judge results). Writes a Markdown table to stdout.")
		fmt.Fprintln(stderr, "No LLM, no cluster required.")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Flags:")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *bench == "" {
		fs.Usage()
		return fmt.Errorf("--bench is required")
	}

	rows, err := eval.BuildComparisonRows(*bench, *scenarioRoot)
	if err != nil {
		return fmt.Errorf("build comparison: %w", err)
	}

	// stdout: Markdown table
	md := eval.RenderComparisonMarkdown(rows)
	if _, err := fmt.Fprint(stdout, md); err != nil {
		return fmt.Errorf("write markdown: %w", err)
	}

	// optional CSV
	if *csvPath != "" {
		if dir := filepath.Dir(*csvPath); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return fmt.Errorf("create csv dir: %w", err)
			}
		}
		f, err := os.Create(*csvPath)
		if err != nil {
			return fmt.Errorf("create csv: %w", err)
		}
		defer f.Close()
		if err := eval.WriteComparisonCSV(f, rows); err != nil {
			return fmt.Errorf("write csv: %w", err)
		}
		fmt.Fprintf(stderr, "csv: %s\n", *csvPath)
	}

	// summary: how many rows had errors
	errCount := 0
	for _, r := range rows {
		if r.Err != "" {
			errCount++
		}
	}
	if errCount > 0 {
		fmt.Fprintf(stderr, "compare: %d/%d rows had errors (see ⚠ in table)\n", errCount, len(rows))
	}
	return nil
}
