package runner

import (
	"context"
	"strings"
)

func (f *featureExecution) refreshChanges(ctx context.Context) error {
	args := []string{"status", "--porcelain=v1", "-z", "--no-renames", "--untracked-files=all"}
	output, err := gitOutput(ctx, f.Root, nil, append(args, sourcePaths()...)...)
	if err != nil {
		return err
	}
	s := &f.session
	s.ChangedFiles, s.SpecFiles, s.PhaseFiles, f.newFiles = nil, nil, nil, nil
	for _, entry := range strings.Split(output, "\x00") {
		if len(entry) < 4 {
			continue
		}
		file := entry[3:]
		s.ChangedFiles = append(s.ChangedFiles, file)
		if featureMarkdownIn(file, specsDir) {
			s.SpecFiles = append(s.SpecFiles, file)
			if entry[0] == '?' || entry[0] == 'A' {
				f.newFiles = append(f.newFiles, file)
			}
		}
		if featureMarkdownIn(file, phasesDir) {
			s.PhaseFiles = append(s.PhaseFiles, file)
		}
	}
	return nil
}
