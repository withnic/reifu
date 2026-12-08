# ADR-029: Android プリセット（`kotlin-android`）と `hook verify` 相対ラッパー解決

Date: 2026-12-06

## Status

Accepted

## Context

Android（Kotlin + Jetpack Compose + Gradle Kotlin DSL）プロジェクトを `reifu new` / `init` で立ち上げる内蔵プリセットがなく、また Gradle Wrapper（`./gradlew`）は Windows では `gradlew.bat` として存在するため、`reifu hook verify` でそのまま `exec.Command("./gradlew", ...)` を呼ぶと Windows で起動できない。

## Decision

1. `kotlin-android` プリセット（`step_timeout: "60m"`、`require_files: ["settings.gradle.kts", "gradlew"]`、`verify_steps: [["./gradlew", "testDebugUnitTest"], ["./gradlew", "lintDebug"]]`）を追加し、Android 固有のローカル設定・署名鍵（`local.properties`・`keystore.properties`・`*.jks`・`*.keystore`・`google-services.json`）を `deny_paths` と `gitignore` に含める（仕様 035）。`gate_steps` は設定しない。
2. `reifu hook verify` は `verify_steps` 先頭要素に `/`・`\`・`:` を含む相対パスが指定された場合、`fsx.ValidateWithinRoot` でプロジェクトルート境界とシンボリックリンク脱出・ドライブ相対パスを検証したうえで `root` 基準に解決し、Windows では拡張子省略時に `.bat` / `.cmd` / `.exe` を検証付きで補完して `sysenv.PrepareCommand` 経由で起動する。

## Consequences

* `gate_steps` を設定しないことで、エミュレータ／実機不要な単体テストと Android Lint に絞る。
* Windows でも `./gradlew` のような相対ラッパーを `hook verify` から起動できる。
