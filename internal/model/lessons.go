package model

type LessonsReport struct {
	Root string           `json:"root"`
	Code LessonFileReport `json:"code"`
	Spec LessonFileReport `json:"spec"`
}

type LessonFileReport struct {
	Path           string `json:"path"`
	Exists         bool   `json:"exists"`
	Items          int    `json:"items"`
	Bytes          int    `json:"bytes"`
	HistoryReports int    `json:"history_reports"`
	Content        string `json:"content,omitempty"`
}

type LessonsExtractReport struct {
	Root         string   `json:"root"`
	Kind         string   `json:"kind"`
	Agent        string   `json:"agent"`
	DryRun       bool     `json:"dry_run"`
	CodeReports  int      `json:"code_reports"`
	SpecReports  int      `json:"spec_reports"`
	UpdatedFiles []string `json:"updated_files"`
	Commit       string   `json:"commit,omitempty"`
	Warnings     []string `json:"warnings,omitempty"`
}
