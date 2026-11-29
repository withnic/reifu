package runner

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/scan"
)

func (e *execution) scanBeforeCommit(ctx context.Context, i int, p *model.PhaseRunRecord, step string) error {
	if e.run.NoCommit {
		return nil
	}
	result, err := scan.Scan(ctx, e.Root, scan.Options{GuardConfig: true, Identity: e.ScanIdentity})
	if err != nil {
		return fmt.Errorf("scan before commit: %w", err)
	}
	if len(result.Findings) == 0 {
		return nil
	}
	rel := p.ImplementLog
	if step == reviewCommitStep {
		rel = p.ReviewReport
	}
	logErr := result.Write(e.Diagnostics)
	file, err := projectPath(e.Root, rel)
	if err == nil {
		var log *os.File
		log, err = os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0644)
		if err == nil {
			err = errors.Join(result.Write(log), log.Close())
		}
	}
	logErr = errors.Join(logErr, err)
	if result.Errors == 0 {
		return logErr
	}
	event := e.phaseEvent(model.EventSecretScanFailed, i, p)
	event.Step = step
	event.Errors, event.Warnings = result.Errors, &result.Warnings
	event.RuleCounts = make(map[string]int)
	for _, finding := range result.Findings {
		event.RuleCounts[finding.Rule]++
	}
	e.emit(event)
	return errors.Join(fmt.Errorf("秘密情報か個人情報が見つかったので、コミットしていません（%d error, %d warning）",
		result.Errors, result.Warnings), logErr)
}
