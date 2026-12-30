# CIの脆弱性監査エラーを解消する

## 指示

> 案を受け入れる、採用するので、デベロップの最新を時々追従しながら実装してほしい。

## 文脈

issue 329の作業ブランチでCIを確認したところ、`Build Windows exe` が `npm audit --omit=dev` で失敗し、Windowsビルドまで進んでいなかった。

## 解釈

依頼そのものの変更ではないが、実装をWindows CIで検証するために必要なので、別チケットで最小限の更新を行う。

## 問題

- `vite`、`vue`、`@vue/server-renderer`、`source-map-js` に新しい脆弱性情報が公開され、監査が失敗する。
- Go 1.26.7の標準ライブラリ（`net/http`、`crypto/tls`、`crypto/x509`、`mime/multipart`）にも新しい脆弱性情報が公開され、`govulncheck` が失敗する。修正版は1.26.12までに揃っている。
- lockfileとGoの版は `develop` と同じ内容だったため、`develop` でも次のCI実行時に失敗する見込み。

## 期待する挙動

- `package.json` の範囲指定を変えずに監査が通る。

## 受け入れ条件

- [x] `package-lock.json` だけを `npm audit fix` で更新し、監査が0件になる。
- [x] 更新後にフロントエンドのテスト、ビルド、操作確認が通る。
- [x] `go.mod`、CI、ReleaseのGoを1.26.12へ揃え、呼び出している脆弱性が0件になる。
- [x] GitHub ActionsのWindowsビルドが通る。
