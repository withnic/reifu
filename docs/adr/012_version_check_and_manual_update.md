# ADR-012: 版の確認と手動更新

Date: 2026-11-29

## Status

Accepted

## Context

reifu の版を確認して更新する機能を入れる。ラン中にエージェントが呼ぶ `reifu hook verify` の挙動が変わるのは避け、利用者が更新時点を把握できるようにしたい。配布物の取り違えや破損は検知したいが、署名用の鍵配布や信頼設定は導入したくない。Windows の `reifu.exe.old` は次回起動時の削除に失敗すると残り（古い reifu のプロセスが動いている間など）、残ったままだと次の更新の名前の変更が失敗し続ける。

## Decision

* 実行ファイルの交換は利用者が明示した `reifu update` に限る。内蔵プリセットでは `reifu update*` を拒否する。
* shikiban の初回導入と同じく、配布物は同じ Release の `checksums.txt` にある SHA-256 と照合する。検証範囲は同じ Release 内のチェックサムとの一致までとする。
* 通知は `run`、`status`、`sync`、`new`、`init` の対話実行終了時に限る。機械出力（`--json`、`--stream-json`、`status --quiet`）、`hook`、`CI` が空でない場合、`REIFU_NO_UPDATE_CHECK=1`、比較不能な版、stderr が端末以外の場合は通信も通知も省く。失敗を含む確認結果と時刻を `os.UserCacheDir()/reifu/update-check.json` に保存し、次の確認まで 24 時間空ける。
* `reifu update` は交換の前に残っている `.old` を消し、消せなければ何も置き換えずに「動いている reifu を終了して再実行」を案内する。
* HTTP とアーカイブ処理は `internal/app`、実行ファイルの交換・復元および Windows の次回起動時のバックアップ削除は `internal/fsx`、端末と導入元の判定は `internal/sysenv` が担当する。取得先と HTTP クライアント、通知の時計とキャッシュ位置を差し替え、ローカルの HTTP サーバーと一時ディレクトリだけで検証する。
* Release の取得は HTTPS に限定し、Go 標準のプロキシ設定に従う。Release JSON の上限は 1 MiB、待ち時間は明示確認で 10 秒、対話実行の通知で 3 秒とする。

## Consequences

* ラン中にエージェントが呼ぶ `reifu hook verify` の挙動が変わらず、利用者が更新時点を把握できる。
* 配布済みのチェックサムで取り違えや破損を検知でき、署名用の鍵配布や信頼設定を導入せずに初回導入と検証方式をそろえられる。
* 残った `.old` のせいで更新が失敗し続けることがない。
