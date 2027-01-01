# フロントエンド実行時エラーの切り分け

この資料は、GUIが表示されない、起動画面のまま止まる、または `フロントエンドエラー` が表示される場合に最初に確認する。Wails、HTML、Vue、Wails API、Go backendのどこまで進んだかを切り分けるための手順をまとめる。

## まず見るログ

配布版では、exeと同じフォルダ配下の `logs/YYYY-MM-DD.log` を確認する。

- `ui wails run begin`: Wails起動処理へ入っている。
- `ui startup begin`: Go側のWails startupへ到達している。
- `ui lifecycle dom_ready`: WebViewのDOM準備まで進んでいる。
- `ui action="frontend_script_loaded"`: frontendのJavaScript assetが読み込まれている。
- `api GetInitialState begin`: Vue側からGo API呼び出しを開始している。
- `api GetInitialState complete`: 初期状態取得が完了している。
- `ui action="frontend_error"`: JavaScript実行時エラーが発生している。
- `ui lifecycle before_close`: ユーザー操作などで終了処理に入っている。
- `ui shutdown complete`: shutdownが完了している。

`frontend_script_loaded api=available` の後に `frontend_error` が出る場合は、Wails APIとHTML表示までは到達しているため、まずVue/JavaScript実行時エラーを疑う。

## よくある原因: template literal内の生バッククォート

`src/frontend/src/main.js` はVue templateを `template: \`...\`` のJavaScript template literalとして書いている。この中に説明文として生のバッククォートを入れると、template literalが途中で閉じられ、後続の文字列がJavaScriptとして評価される。

例:

```js
template: `
  <p>AvatarBeaconは `/avatar/parameters/avatar_beacon/coord/x` を送信します。</p>
`
```

この例では `/avatar/...` が意図せずJavaScript式として評価され、起動時に `Uncaught ReferenceError: avatar is not defined` のようなエラーになることがある。ビルドは通る場合があるため、runtimeで初めて発覚する。

## この原因であるという同定方法

次の条件が揃う場合、このパターンを強く疑う。

1. 起動画面に `フロントエンドエラー: Uncaught ReferenceError: ... is not defined` が表示される。
2. ログに `frontend_script_loaded api=available` が出た直後、`frontend_error` が出ている。
3. エラーURLが `http://wails.localhost/assets/index-*.js:行:列` を指している。
4. `src/frontend/src/main.js` の `template: \`...\`` 内に説明用の生バッククォートがある。

確認コマンド:

```bash
node scripts/check-frontend-template-literals.mjs
rg -n "\x60" src/frontend/src/main.js
```

`rg` の結果を見るときは、Vue templateの開始 `template: \`` から閉じバッククォートまでの範囲に、説明文用のバッククォートが混ざっていないか確認する。

## 対処方法

Vue template内では、説明文用の生バッククォートを使わない。

- コード風に見せたいOSC addressやパスは `<code>...</code>` で書く。
- 単なる強調なら日本語の鉤括弧や通常テキストにする。
- 長い説明文や動的テキストは、必要に応じて `data`、`computed`、または別コンポーネントへ逃がす。

修正後は最低限、次を実行する。

```bash
node scripts/check-frontend-template-literals.mjs
node scripts/check-wails-api-surface.mjs
npm run build
cd src && GOCACHE=/tmp/clipforvrchat-go-cache go test ./...
```

Release workflowでは `Check frontend template literals` が通っていることも確認する。

## よくある原因: runtime templateのタグ不整合

`src/frontend/src/main.js` はVue Single File Componentではなく、`createApp({ template: \`...\` })` のruntime templateを使っている。そのため、`npm run build` が成功しても、template内のHTML/Vue構文不整合はアプリ起動時のVue mountまで検出されないことがある。

例:

```html
<template v-if="mode === 'a'">
  <div>...</div>
</template>
</div>
<template v-else-if="mode === 'b'">
  <div>...</div>
</template>
```

この例では `v-if` と `v-else-if` の間に余分な `</div>` が入り、Vue compilerが `Element is missing end tag.` や `Invalid end tag.` を出す。配布版では `frontend_mount_error` として `SyntaxError: https://vuejs.org/error-reference/#compiler-24` などが記録される。

## この原因であるという同定方法

次の条件が揃う場合、このパターンを疑う。

1. ログに `frontend_script_loaded api=available` が出ている。
2. `api GetInitialState begin` が出ていない。
3. `frontend_mount_error` または `frontend_error` に `compiler-24`、`Element is missing end tag.`、`Invalid end tag.` のいずれかが出ている。
4. `src/frontend/src/main.js` のVue template内で、`v-if` / `v-else-if` / `v-else` の連鎖や閉じタグを最近変更している。

確認コマンド:

```bash
node scripts/check-vue-runtime-template.mjs
```

## 対処方法

`src/frontend/src/main.js` のtemplate内で、エラー行付近のタグ対応と `v-if` / `v-else-if` / `v-else` の隣接関係を修正する。`v-else-if` と `v-else` は、対応する `v-if` の直後に置き、間に別要素や余分な閉じタグを挟まない。

修正後は最低限、次を実行する。

```bash
node scripts/check-frontend-template-literals.mjs
node scripts/check-vue-runtime-template.mjs
node scripts/check-wails-api-surface.mjs
npm run build
cd src && GOCACHE=/tmp/clipforvrchat-go-cache go test ./...
```

Release workflowでは `Check Vue runtime template` が通っていることも確認する。

## CIのDevTools endpoint未検出をGUI起動失敗と誤認しない

パッケージ済みWails exeへ `WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS=--remote-debugging-port=...` を渡しても、GitHub-hosted Windows runnerではDevTools HTTP endpointが公開されない場合がある。exeプロセスが生存したままendpointだけがtimeoutする状態は、GUIまたはFrontendの起動失敗を直接意味しない。

CIの実exe smokeでは、アプリ自身が `logs/YYYY-MM-DD.log` へ出す次の到達点を使用する。

1. `ui lifecycle dom_ready`
2. `ui action="frontend_script_loaded"`
3. `api GetInitialState complete`

この3点が同じ起動のログへ順に出れば、WebView2 DOM、ビルド済みFrontend JavaScript、FrontendからGo backendへの初期API呼び出しまで到達している。DevTools endpointは取得できた場合の追加情報として扱い、通常の起動smokeの必須条件にはしない。DOM操作を伴う実exe E2Eを追加する場合は、CDPが安定して利用できるrunnerを別途選定する。

GitHub-hosted Windows runnerは管理者権限で実行されるため、通常の配布版exeをそのまま起動すると、管理者起動拒否のnative dialogでWails開始前に待機する。この場合はdiagnostic log自体が生成されない。CIでは `ciguismoke` build tagを付けた非配布バイナリだけ管理者起動拒否を回避する。Release workflowはこのtagを付けず、配布版の安全仕様を維持する。

## スイッチの表示だけが切り替え前に戻る

「自動化」の一覧から停止後、定期撮影は停止済みでもスイッチだけがオンに見える場合があります。保存後の値、スケジューラーの状態、画面上の `input.checked` を比べます。画面を開き直すと直る場合は、チェックボックスの `@click.prevent` を確認してください。

クリックをキャンセルすると、Vueが更新を終えた後でブラウザがチェックを元の値に戻すことがあります。`@change` でいったん現在の設定値に同期させ、適用した状態を `:checked` から表示します。Edgeで開始、入力エラー中の停止と投稿確認のキャンセルを試し、再表示する前にスイッチと実際の状態を確認してください。

## UI表示不具合時の基本順序

1. 最新の `logs/YYYY-MM-DD.log` を読む。
2. `ui wails run begin`、`startup begin`、`dom_ready`、`frontend_script_loaded`、`GetInitialState begin/complete`、`frontend_error` の順に到達点を確認する。
3. 起動画面に表示された進捗またはエラー文を確認する。
4. `frontend_error` がある場合は、ビルド済みassetの行番号と `src/frontend/src/main.js` の該当箇所を対応させる。
5. `frontend_error` がなく `GetInitialState begin` で止まる場合は、Go APIまたはbackend初期化を疑う。
6. `before_close` が出ている場合は、手動終了か自動終了かを時刻と操作履歴で切り分ける。

この手順で新しい既知パターンが見つかった場合は、このファイルへ原因、同定方法、対処方法を追記する。
