package worktree

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/syncer"
	"github.com/withnic/reifu/internal/sysenv"
)

const legacyRootInstruction = `# Git bare ワークツリー管理

このディレクトリは Git bare リポジトリとワークツリーをまとめる親ディレクトリです。
作業対象が決まったら、そのワークツリーの CORE.md・設定・スキルを正本として読んでください。
変更作業には reifu worktree add で専用のワークツリーを作成し、main/ は参照に使ってください。
`

const rootInstruction = `# Git bare ワークツリー管理

このディレクトリは Git bare リポジトリとワークツリーをまとめる親ディレクトリです。

- **開始時**: コンテキスト節約のためまず ` + "`STATUS.md`" + ` のみを読み、必要に応じて ` + "`HANDOFF.md`" + ` や ` + "`INDEX.md`" + ` を参照してください。
- **作業対象**: 対象ワークツリーが決まったら、そのワークツリーの ` + "`CORE.md`" + `・設定・スキルを正本として読んでください。変更作業は ` + "`reifu worktree add`" + ` で専用ワークツリーを作成して行い、` + "`main/`" + ` は参照に使ってください。
- **区切り更新**: 作業の区切りごとに ` + "`STATUS.md`" + `（最大80行以内）を上書き更新し、セッション・エージェント間の引き継ぎ事項（直近の進捗・決定事項・要約/調査ログ）は ` + "`HANDOFF.md`" + ` に記録してください。
- **完了時の後処理**: 親ディレクトリ側やタスクの完了時は以下を行ってください。
  1. 得られた知見を ` + "`knowledge/`" + ` 配下へ抽出する
  2. ` + "`INDEX.md`" + ` を更新する
  3. ` + "`STATUS.md`" + ` を完了状態に更新・処理する
`

type SyncRootOptions struct {
	Dir      string
	DryRun   bool
	Warnings io.Writer
}

func SyncRoot(ctx context.Context, opts SyncRootOptions) (model.WorktreeSyncRootResult, error) {
	result := model.WorktreeSyncRootResult{DryRun: opts.DryRun, WrittenFiles: []string{}, LinkedSkills: []string{}}
	repo, err := ResolveRepo(ctx, opts.Dir)
	if err != nil {
		return result, err
	}
	if repo.BareRoot == "" {
		return result, fmt.Errorf("sync-root requires a bare worktree layout")
	}
	result.BareRoot, result.SourceWorktree = repo.BareRoot, repo.SourceWorktree
	for _, entry := range repo.Entries {
		if !entry.Bare && containsPath(entry.Path, repo.BareRoot) {
			return result, fmt.Errorf("bare root %q is inside worktree %q", repo.BareRoot, entry.Path)
		}
	}
	cfg, found, err := loadConfig(repo.SourceWorktree)
	if err != nil {
		return result, err
	}
	if !found {
		return result, fmt.Errorf("sync-root requires %s in an existing source worktree", syncer.MasterPath)
	}
	env, err := sysenv.Detect(repo.BareRoot)
	if err != nil {
		return result, err
	}
	// Use the source configuration in memory. The bare root needs only the
	// generated settings and their sync state.
	disabled := false
	cfg.Skills = model.SkillsConfig{Enabled: &disabled}
	cfg.Agents.GeminiContextFile = "GEMINI.md"
	master, err := json.Marshal(cfg)
	if err != nil {
		return result, err
	}
	agents := []struct {
		name  model.AgentName
		entry string
	}{{model.AgentCodex, "AGENTS.md"}, {model.AgentClaude, "CLAUDE.md"}, {model.AgentGemini, "GEMINI.md"}}
	const sourceSkills = ".agents/skills"
	run := func() error {
		for _, path := range []string{syncer.MasterPath, syncer.StatePath, ".agents/rules/reifu-agent.md",
			".claude/settings.json", ".claude/rules/reifu-agent.md", ".codex/config.toml", syncer.CodexRulesPath, ".gemini/settings.json",
			statusFileName, handoffFileName, indexFileName, knowledgeDirName} {
			if _, err := fsx.PathWithoutLinks(repo.BareRoot, path); err != nil {
				return err
			}
		}
		var newEntries, updateEntries []string
		for _, agent := range agents {
			if !slices.Contains(cfg.Agents.Targets, agent.name) {
				continue
			}
			path, err := fsx.PathWithoutLinks(repo.BareRoot, agent.entry)
			if err != nil {
				return err
			}
			info, err := os.Lstat(path)
			if os.IsNotExist(err) {
				newEntries = append(newEntries, agent.entry)
				continue
			}
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() {
				return fmt.Errorf("entry file %q must be a regular file", path)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			switch {
			case bytes.Equal(data, []byte(rootInstruction)):
			case bytes.Equal(data, []byte(legacyRootInstruction)):
				updateEntries = append(updateEntries, agent.entry)
			default:
				return fmt.Errorf("entry file %q already exists with different content; move it aside and rerun sync-root to generate the entry", path)
			}
		}

		type rootDoc struct {
			name    string
			content func() string
		}
		docs := []rootDoc{
			{
				name: statusFileName,
				content: func() string {
					return renderInitialStatus(repo.Entries, func(branch string) bool {
						return isProtectedBranch(ctx, repo, cfg.Worktree, branch)
					})
				},
			},
			{name: handoffFileName, content: func() string { return handoffTemplate }},
			{name: indexFileName, content: func() string { return indexTemplate }},
		}
		var newDocs []rootDoc
		for _, doc := range docs {
			path, err := fsx.PathWithoutLinks(repo.BareRoot, doc.name)
			if err != nil {
				return err
			}
			info, err := os.Lstat(path)
			if os.IsNotExist(err) {
				newDocs = append(newDocs, doc)
				continue
			}
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() {
				return fmt.Errorf("root document %q must be a regular file", path)
			}
		}

		knowledgePath, err := fsx.PathWithoutLinks(repo.BareRoot, knowledgeDirName)
		if err != nil {
			return err
		}
		createKnowledgeDir := false
		if info, err := os.Lstat(knowledgePath); os.IsNotExist(err) {
			createKnowledgeDir = true
		} else if err != nil {
			return err
		} else if !info.IsDir() || sysenv.IsPathLink(info) {
			return fmt.Errorf("knowledge directory %q must be an ordinary directory", knowledgePath)
		}

		if _, err := fsx.PathWithoutLinks(repo.SourceWorktree, sourceSkills); err != nil {
			return err
		}
		skills, err := fsx.DiscoverSkills(repo.SourceWorktree, sourceSkills)
		if err != nil {
			return err
		}
		targets := []string{sourceSkills}
		if slices.Contains(cfg.Agents.Targets, model.AgentClaude) {
			targets = append(targets, ".claude/skills")
		}
		var pending []string
		for _, skill := range skills {
			changed := false
			for _, target := range targets {
				needed, err := fsx.SyncWorktreeSkill(repo.SourceWorktree, filepath.Join(sourceSkills, skill),
					repo.BareRoot, filepath.Join(target, skill), true)
				if err != nil {
					return err
				}
				changed = changed || needed
			}
			if changed {
				pending = append(pending, skill)
			}
		}

		if err := ctx.Err(); err != nil {
			return err
		}
		synced, err := syncer.SyncInit(repo.BareRoot, syncer.Options{
			Create: true, NoHooks: true, DryRun: opts.DryRun, TargetOS: env.TargetOS(), Warnings: opts.Warnings,
			Instructions:            map[model.AgentName][]byte{model.AgentClaude: nil, model.AgentAgy: []byte(rootInstruction)},
			InlineInstructionHeader: "generated by reifu worktree sync-root.",
		}, master)
		if err != nil {
			return err
		}
		result.WrittenFiles = append(result.WrittenFiles, synced.ChangedPaths...)
		for _, entry := range newEntries {
			if !opts.DryRun {
				if err := fsx.WriteNewFileAtomic(repo.BareRoot, entry, []byte(rootInstruction)); err != nil {
					return err
				}
			}
			result.WrittenFiles = append(result.WrittenFiles, entry)
		}
		for _, entry := range updateEntries {
			if !opts.DryRun {
				if err := fsx.WriteFileAtomic(repo.BareRoot, entry, []byte(rootInstruction)); err != nil {
					return err
				}
			}
			result.WrittenFiles = append(result.WrittenFiles, entry)
		}
		for _, doc := range newDocs {
			if !opts.DryRun {
				body := doc.content()
				if err := fsx.WriteNewFileAtomic(repo.BareRoot, doc.name, []byte(body)); err != nil {
					return err
				}
				if doc.name == statusFileName {
					if lines := statusLineCount(body); lines > maxStatusLines && opts.Warnings != nil {
						fmt.Fprintf(opts.Warnings, "warning: %s has %d lines (limit %d); archive or trim completed entries\n", statusFileName, lines, maxStatusLines)
					}
				}
			}
			result.WrittenFiles = append(result.WrittenFiles, doc.name)
		}
		if createKnowledgeDir {
			if !opts.DryRun {
				if err := fsx.EnsureDirWithinRoot(repo.BareRoot, knowledgeDirName); err != nil {
					return err
				}
			}
			result.CreatedDirs = append(result.CreatedDirs, knowledgeDirName)
		}
		for _, skill := range pending {
			if !opts.DryRun {
				for _, target := range targets {
					if _, err := fsx.SyncWorktreeSkill(repo.SourceWorktree, filepath.Join(sourceSkills, skill),
						repo.BareRoot, filepath.Join(target, skill), false); err != nil {
						return err
					}
				}
			}
			result.LinkedSkills = append(result.LinkedSkills, skill)
		}
		return nil
	}
	if opts.DryRun {
		err = run()
	} else {
		err = fsx.WithFileLock(repo.BareRoot, run)
	}
	return result, err
}
