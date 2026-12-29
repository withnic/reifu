package model

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestWorktreeConfigJSON(t *testing.T) {
	var cfg ReifuConfig
	if err := json.Unmarshal([]byte(`{"worktree":{"copy_files":["local.txt"],"trust":true,"approve_gate":true,"post_create":["setup"],"open_command":["editor","-n"],"protected_branches":["main","develop"]}}`), &cfg); err != nil {
		t.Fatal(err)
	}
	want := WorktreeConfig{CopyFiles: []string{"local.txt"}, Trust: true, ApproveGate: true, PostCreate: CommandList{{"setup"}}, OpenCommand: []string{"editor", "-n"}, ProtectedBranches: []string{"main", "develop"}}
	if !reflect.DeepEqual(cfg.Worktree, want) {
		t.Fatalf("got %#v, want %#v", cfg.Worktree, want)
	}
	// Single-command post_create marshals as a 1D string array for compatibility.
	data, err := json.Marshal(cfg.Worktree)
	if err != nil || !strings.Contains(string(data), `"post_create":["setup"]`) {
		t.Fatalf("single post_create JSON = %s, err = %v", data, err)
	}
	// Multi-command post_create unmarshals and marshals as [][]string.
	var multi ReifuConfig
	if err := json.Unmarshal([]byte(`{"worktree":{"post_create":[["cmd1","a"],["cmd2"]]}}`), &multi); err != nil {
		t.Fatal(err)
	}
	wantMulti := CommandList{{"cmd1", "a"}, {"cmd2"}}
	if !reflect.DeepEqual(multi.Worktree.PostCreate, wantMulti) {
		t.Fatalf("got %#v, want %#v", multi.Worktree.PostCreate, wantMulti)
	}
	data, err = json.Marshal(multi.Worktree)
	if err != nil || !strings.Contains(string(data), `"post_create":[["cmd1","a"],["cmd2"]]`) {
		t.Fatalf("multi post_create JSON = %s, err = %v", data, err)
	}
	for _, c := range []WorktreeConfig{want, {}, {CopyFiles: []string{}, PostCreate: CommandList{}, OpenCommand: []string{}}} {
		cfg.Worktree = c
		data, err := json.Marshal(cfg)
		if err != nil || strings.Contains(string(data), "\"worktree\":") == c.empty() {
			t.Fatalf("unexpected JSON %s: %v", data, err)
		}
	}
}

func TestWorktreeConfigValidation(t *testing.T) {
	cfg := ReifuConfig{Version: 1, Project: ProjectMeta{Preset: "minimal"}}
	for _, path := range []string{"", ".", "/tmp/local", "C:\\local", "C:local", "\\\\server\\local", "../local", "sub\\..\\local", ".git", "./.bare", ".GiT/config", "sub/.bare/config"} {
		t.Run(path, func(t *testing.T) {
			cfg.Worktree = WorktreeConfig{CopyFiles: []string{path}}
			if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "worktree.copy_files[0]") {
				t.Fatalf("unexpected validation error: %v", err)
			}
		})
	}
	for _, config := range []WorktreeConfig{
		{PostCreate: CommandList{{" \t", "arg"}}},
		{PostCreate: CommandList{{"ok"}, {""}}},
		{PostCreate: CommandList{{"ok", "bad\narg"}}},
		{OpenCommand: []string{""}},
		{ProtectedBranches: []string{"main", " \t"}},
	} {
		cfg.Worktree = config
		if err := cfg.Validate(); err == nil {
			t.Fatalf("expected error for %#v", config)
		}
	}
	cfg.Worktree = WorktreeConfig{CopyFiles: []string{"sub\\local.txt", "sub\\local.txt"}, PostCreate: CommandList{{"a", "1"}, {"b"}}, OpenCommand: []string{"editor", ""}}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
}
