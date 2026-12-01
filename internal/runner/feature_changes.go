package runner

import (
	"context"
	"slices"
	"strings"
)

// changedEntries lists raw "XY path" status entries outside runtime files.
func changedEntries(ctx context.Context, root string) ([]string, error) {
	args := []string{"status", "--porcelain=v1", "-z", "--no-renames", "--untracked-files=all"}
	output, err := gitOutput(ctx, root, nil, append(args, sourcePaths()...)...)
	return strings.Split(output, "\x00"), err
}

func (f *featureExecution) refreshChanges(ctx context.Context) error {
	entries, err := changedEntries(ctx, f.Root)
	if err != nil {
		return err
	}
	s := &f.session
	s.ChangedFiles, s.SpecFiles, s.PhaseFiles, f.newFiles = nil, nil, nil, nil
	for _, entry := range entries {
		if len(entry) < 4 {
			continue
		}
		file := entry[3:]
		// A staged deletion and a new file at the same path are two entries.
		if !slices.Contains(s.ChangedFiles, file) {
			s.ChangedFiles = append(s.ChangedFiles, file)
		}
		if entry[0] == 'D' || entry[1] == 'D' {
			continue
		}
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
