# Issues

このディレクトリは、実装タスクや調査タスクを Markdown で管理するためのものです。

状態はリポジトリ上の実装状況をもとに整理しています。実機確認が必要なものは「要確認」としています。
作業が完了したチケットはこの一覧から外し、チケットファイルを `issues/closed/vX.Y.Z/` などの分類フォルダへ移動して `issues/closed/README.md` に状態 `完了` の行として追加します。

| No. | Issue | 状態 | 対応バージョン | 概要 |
| --- | --- | --- | --- | --- |
| 121 | [自動撮影をローカル視点基準とStream方式中心に修正する](121-stream-camera-local-view-and-error-ux.md) | 要確認 | `v0.1.8` | ローカル視点、テスト撮影、失敗表示、UI文言、Stream方式を修正する。 |
| 129 | [Spout受信ヘルパーを追加する](129-add-spout-capture-helper.md) | 要確認 | `v0.1.8` | Windows同梱のSpout受信ヘルパーでsender列挙と1フレームPNG保存を行う。 |
| 130 | [Spout sender設定と診断UIを追加する](130-add-spout-sender-settings-and-diagnostics.md) | 要確認 | `v0.1.8` | 自動撮影タブからSpout helper確認、sender一覧取得、sender選択/自動選択を設定できるようにする。 |
| 131 | [自動撮影Stream方式をSpoutヘルパーへ統合する](131-integrate-spout-helper-into-auto-capture.md) | 要確認 | `v0.1.8` | Stream方式でFFmpeg画面キャプチャではなくSpoutヘルパーから画像を取得する。 |
| 132 | [Spout取得画像とメタデータを検証する](132-validate-spout-capture-output-and-metadata.md) | 要確認 | `v0.1.8` | Spout取得画像の有効性とsender情報を検証し、sidecar/Discordへ紐づける。 |
| 134 | [CI/ReleaseでSpoutヘルパーをビルド/同梱する](134-package-spout-helper-in-ci-release.md) | 要確認 | `v0.1.8` | Windows CI/ReleaseでSpoutヘルパーと必要DLL/ライセンスをビルド・同梱・検証する。 |
| 141 | [自動撮影構図UIへ `player_local` を統合する](141-integrate-player-local-coordinate-ui.md) | 要確認 | `v0.1.8` | 構図設定、現在Pose保存/追加、リセット、移動、テスト撮影を座標系に対応させる。 |
| 166 | [v0.1.8-a13作成可能状態まで未完了項目を解消する](166-prepare-v018-a13-readiness.md) | 要確認 | `v0.1.8` | a13作成前に未完了issueを実装・検証し、残課題を再チケット化する。 |
| 171 | [Spout helperを本体exeへ埋め込み単一exe配布にする](171-embed-spout-helper-single-exe-release.md) | 要確認 | `v0.1.8` | C案採用に基づき、通常利用者向けReleaseを単一exe主導線へ戻し、分離版zipも検証用に残す。 |
| 173 | [専用アバターギミックOSCでHead/avatar基準Poseを自動取得する](173-implement-avatar-osc-basis-bridge.md) | 要確認 | `v0.1.8` | YL-ATG方式を参考に、専用アバターギミックからOSCでHead/avatar基準Poseを受け取り `player_local` basisへ使う機能を実装する。 |
| 175 | [CIでアバターギミック元ファイルzipを配布する](175-package-avatar-gimmick-source-zip.md) | 要確認 | `v0.1.8-a17` | `Assets/PoppoWorks/AvatarBeacon/...` に配置したPrefab等をCIで元ファイルzip化し、`.unitypackage` は手作業で作成してGitHub Releaseへ添付する。 |
| 176 | [YL-ATGを参考にAvatarBeaconアバターギミックを作成する](176-create-clipforvrchat-avatar-gimmick-from-yl-atg-reference.md) | 要確認 | `v0.1.8-a24` | ユーザー配置済みのATG_ForAvatar packageを参考に汎用アバターギミックAvatarBeaconを作成し、`coord/*` と `forward/*` の汎用OSC parameter、YL-ATG由来部分のMITライセンス表記、stale診断、10秒ごとのOSC summaryログ、`avatar_osc` 初期値化、受信器維持、受信状態の自動更新とyaw表示を整備する。 |
| 177 | [自動処理Webhookの通常投稿フォールバックを明確にする](177-clarify-discord-webhook-fallback-for-auto-processing.md) | 要確認 | `v0.1.8-a18` | 自動処理専用Webhookが空欄の場合に通常投稿用Webhookへフォールバックする表示と保存前確認条件を整理する。 |
| 178 | [avatar_osc受信状態でmanual基準Pose未設定エラーが出る](178-fix-avatar-osc-status-misleading-manual-basis-error.md) | 要確認 | `v0.1.8-a18` | Avatar OSC未受信時にmanual基準Pose未設定エラーが出る表示を修正し、AvatarBeaconのbasis parameter確認先を分かりやすくする。 |
| 179 | [a18でGUIが表示されずavatar_oscエラーが大量出力される](179-fix-a18-gui-not-showing-avatar-osc-log-loop.md) | 要確認 | `v0.1.8-a21` | a18起動直後にAvatar OSC受信処理が大量ログを出し、GUI表示を阻害する問題を修正し、GUI起動診断ログと起動進捗表示で切り分けやすくする。a20で見つかったfrontend template由来の `avatar is not defined` も修正する。 |
| 180 | [a25でSpout PNG保存が失敗し、AvatarBeacon受信状態の説明が冗長](180-fix-a25-spout-png-encoder-and-avatarbeacon-status-note.md) | 要確認 | `v0.1.8-a26` | Spout helperのWIC PNG書き出しをRGBA非対応環境でも動く形式へ直し、AvatarBeacon受信状態の常時説明文を削除する。 |
| 181 | [自動撮影後にUser Camera状態をできるだけ元へ戻す](181-restore-user-camera-state-after-auto-capture.md) | 要確認 | `v0.1.8-a26` | 撮影前のUser Camera状態を可能な範囲で取得し、撮影後にMode/Streaming/Pose/Zoom/Exposure/mask類を復元する。取得できない項目は設定画面の復元用デフォルト値で戻せるようにする。 |
| 182 | [Stream Camera起動直後にSpout senderが出る前に失敗する](182-wait-for-spout-sender-after-stream-camera-osc.md) | 要確認 | `v0.1.8-a27` | Stream方式でOSC送信後、Spout sender生成をtimeout内で待ち、必要に応じてStream起動OSCを再送する。 |
| 183 | [Spout取得直後の空フレームが透明PNGとして保存される](183-wait-for-valid-spout-frame-and-avoid-failed-output.md) | 要確認 | `v0.1.8-a29` | Stream方式でSpout起動直後の空フレームを保存せず、有効フレーム待機と失敗出力の隔離を行う。 |
| 184 | [情報画面の他所取得ファイル注意文を削除する](184-remove-info-screen-third-party-file-warning.md) | 要確認 | `v0.1.8-a29` | 情報画面の公式配布場所案内から、他所取得ファイルに関する責任否認文を削除する。 |
| 185 | [診断zip暗号化テストの一時鍵時刻を安定化する](185-stabilize-diagnostic-encryption-test-key-time.md) | 要確認 | `v0.1.8-a29` | 診断zip暗号化テストのOpenPGP一時鍵作成時刻を安定化し、ローカルgo testの時刻揺らぎ失敗を防ぐ。 |
| 187 | [カメラ未起動/起動直後のStream Camera Spout取得を安定化する](187-stream-camera-start-and-blank-spout-frame-diagnostics.md) | 要確認 | 未定 | Streamingの互換OSC送信とblank-frame統計ログで、Stream Camera/Spout取得失敗を切り分ける。 |
| 188 | [別パス/別バージョンを含めてClipForVRChatを単一起動にする](188-global-single-instance-across-install-paths.md) | 要確認 | `v0.1.8` | OSC port競合を避けるため、配置パスやバージョンが違っても単一起動にし、既存を閉じる/アクティブ化する選択肢を出す。 |
| 189 | [VRChatから受信したOSCを他アプリ向けに別ポートへ転送できるようにする](189-forward-vrchat-osc-to-secondary-ports.md) | 要確認 | `v0.1.8` | ClipForVRChatが代表して受信したVRChat OSC packetを設定した別ポートへ転送し、他OSC受信アプリとのポート競合を避ける。 |
| 191 | [UI上のすべてのボタンにマウスオーバー説明を追加する](191-add-hover-descriptions-to-all-ui-buttons.md) | 要確認 | `v0.1.8` | すべてのUIボタンに、機能・対象・注意点が分かるマウスオーバー説明を追加する。 |
| 192 | [OSCタブに送受信OSCのリアルタイムログ表示を追加する](192-add-realtime-osc-log-panel-to-osc-tab.md) | 要確認 | `v0.1.8-a34` | OSCタブ最下部に送受信/forwardの一時リアルタイムログを表示し、正規表現フィルタとコピー機能を追加する。 |
| 195 | [AvatarBeaconのOSC送信頻度と負荷影響を評価し、送信頻度を設定可能にする](195-evaluate-avatarbeacon-osc-send-rate-and-rate-limit.md) | 要確認 | `v0.1.8` | 静的確認ではPrefab側に送信頻度/レート制限のInspector項目は見当たらず、実機計測と別実装の可否検討が必要。 |
| 196 | [設定画面タブ内の項目を概要行と詳細設定画面へ整理する](196-reorganize-settings-tab-detail-screens.md) | 要確認 | `v0.1.8` | 自動撮影タブなど長くなった設定項目を、概要行と詳細設定画面へ分けて見通しを改善する。 |
| 197 | [開始時に撮影を初期ONにし、OSC基準確定後かつワールド移動中でない時だけ実行する](197-capture-on-start-after-avatar-osc-ready-and-world-stable.md) | 要確認 | `v0.1.8` | 開始時撮影を初期ONにし、AvatarBeacon basis ready後、かつワールド移動中でない安定状態でだけ実行する。 |
| 199 | [a35でStream Camera起動済みでもSpout有効映像待ちがtimeoutする](199-a35-spout-black-frame-timeout-with-stream-camera-active.md) | 要確認 | `v0.1.8` | Stream Camera/Spout ONでsenderと1920x1080フレームは取れるが、黒フレーム扱いのままtimeoutする問題を、frame進捗/receive状態/blank統計で切り分ける。 |
| 200 | [このPoseへカメラ移動でavatar_osc基準のplayer_local変換を使う](200-fix-move-camera-to-view-avatar-osc-player-local.md) | 要確認 | `v0.1.8` | カメラ移動APIでもAvatarBeaconの `avatar_osc` basisを使ってplayer_local構図をworld poseへ変換し、変換ログを出す。 |
| 201 | [a36でStream Camera起動済みでもSpout取得が透明フレームになる](201-a36-spout-transparent-frame-with-stream-camera-active.md) | 要確認 | `v0.1.8` | sender frame番号不変かつ全透明のSpout失敗を明確なエラー文で切り分ける。helper改善は実機確認が必要。 |
| 202 | [Spout helperに録画デバッグ出力を追加し起動コンソールを隠す](202-add-spout-helper-debug-recording-and-hide-console.md) | 要確認 | `v0.1.8` | Spout helperで受信RGBAフレームとmetadata/logを保存できるデバッグ引数を追加し、テスト撮影から有効化できるようにする。 |
| 208 | [自動撮影説明を改善し、カメラ自動起動/終了を既定OFFにする](208-improve-auto-capture-help-and-disable-camera-auto-open-close.md) | 要確認 | `v0.1.8` | 自動撮影説明とAvatarBeacon状態表示を整理し、Camera OSCの不安定さを避けるためカメラ自動起動/終了を設定化して既定OFFにする。 |
| 241 | [AvatarBeacon_mainとAvatarBeacon_12を追加しparameter pathをavatar_beacon配下へ変更する](241-add-avatarbeacon-main-and-12-prefabs-with-prefixed-parameters.md) | 要確認 | 未定 | AvatarBeaconのmain方式Prefabを通常版として追加し、12方式Prefabと `avatar_beacon/...` parameter pathへ移行する。 |
| 284 | [実機確認を減らす自動検証基盤を追加する](284-add-automated-verification-infrastructure.md) | 要確認 | `v0.1.8-rc4` | C++/Frontend/OSC/実Wails GUIの自動検証を段階的にCIへ追加する。 |
| 285 | [Webhook URL保存時の確認ダイアログ循環を防ぐ](285-prevent-repeated-settings-confirmation-dialogs.md) | 要確認 | `v0.1.8-rc5` | 重要設定確認と自動投稿確認を各1回に限定し、確認後の保存を完了させる。 |
| 323 | [自動撮影中の設定保持・終了処理・定期撮影UI・待機時間調整を改善する](323-improve-autocapture-interaction-and-timing.md) | 要確認 | `v0.1.8-rc6` | 設定保持、Camera Lock/Flying解除、定期撮影UI移動、ms待機設定、構図ごとの最新basis反映を行う。 |
| 324 | [設定画面を縦ナビゲーションとカテゴリ別ペインへ再設計する](324-redesign-settings-with-vertical-navigation.md) | 要確認 | `v0.1.8-rc6` | 横タブを左の縦ナビゲーションへ変え、縮小・投稿・撮影と補助設定を整理する。 |
| 325 | [v0.1.8-rc6を公開して実機確認可能にする](325-release-v0.1.8-rc6.md) | 要対応 | `v0.1.8-rc6` | Release Notesと対象Issueを更新し、prereleaseと3種類の配布Assetを作成・確認する。 |
| 327 | [GUIをシンプルでモダンなデザインへ刷新する](327-refresh-gui-design.md) | 要確認 | 未定 | 左サイドバー、余白の少ないレイアウト、統一配色、ライト/ダーク追従、既定ウィンドウ拡大へ刷新する。Windows実機確認待ち。 |
| 329 | [採用したUI再設計案を実アプリへ実装する](329-implement-adopted-ui-redesign.md) | 要確認 | 未定 | マルチカメラを含む配置を見直し、Windowsで主要操作と画面復元を検証済み。VRChat連携中の接続や履歴の表示を確認する。 |
| 341 | [マルチカメラを写真・カメラと並ぶ独立タブにする](341-collage-camera.md) | 要確認 | 未定 | 送信元を明示した順次撮影と定期撮影をWindowsで検証済み。固定Dolly退避後の本体やマーカーの見え方をVRChatで確認する。 |
| 342 | [自動撮影で似た画像の保存・Discord投稿を省けるか調べる](342-auto-capture-similarity.md) | 要対応 | 未定 | 通常のカメラとマルチカメラの定期撮影で前回画像との比較を検討する。 |

## 状態の意味

| 状態 | 意味 |
| --- | --- |
| 完了 | 実装、テスト、またはドキュメント作成が完了している。 |
| 要対応 | 問題を整理済みで、実装またはドキュメント更新が必要。 |
| 要確認 | 修正は入っているが、対象環境や実機での再現確認が必要。 |
| 一部将来対応あり | 主要な受け入れ条件は満たしているが、明示的に将来対応へ回した項目が残っている。 |
