# ClipForVRChat 仕様

## 概要

ClipForVRChat は、VRChat ユーザー向けの Windows デスクトップアプリです。

VRChat の外部画像読み込みで扱いやすいように、画像を 2048x2048 以内へ縮小し、必要に応じて Discord に投稿し、投稿された画像URLをすばやくクリップボードへコピーします。

アプリ本体は Go と Wails で実装します。

## 目的

- 入力画像を 2048x2048 以内に収める。
- 縦横比を維持する。
- 元画像が制限内なら拡大しない。
- 設定に応じて縮小画像をローカル保存する。
- 設定に応じて縮小画像を Discord Webhook に投稿する。
- 設定に応じて画像内のQRコードURLを検出し、Discord投稿本文と結果画面に表示する。
- 可能な場合、画像URLまたは画像データをクリップボードへ保持する。
- 複数画像のときはURL一覧UIを表示する。
- 設定は exe と同じ場所の JSON に保存する。
- 取得した画像URLを履歴として保存し、起動時に過去画像を確認できるようにする。

## やらないこと

- ユーザーがJSONを直接編集する前提の設定運用。
- 初期版でのDiscord以外のアップロード先対応。
- Discord添付URLの長期永続性保証。

## アプリ名

```txt
ClipForVRChat
```

実行ファイル名:

```txt
ClipForVRChat.exe
```

タイトルバー:

```txt
ClipForVRChat vX.Y.Z
```

開発ビルドなど、タグが埋め込まれていない場合は `dev` を表示します。

## 対象環境

初期対象:

- Windows

使用技術:

- Go
- Wails

## 入力

### 引数なし

引数なしで起動された場合、現在のクリップボード画像を処理します。

クリップボードに画像がない場合は、画像をコピーしてから再実行するか、画像ファイルを引数に指定するよう案内するエラーを表示します。

### exeへのD&D/起動引数

Windowsで `ClipForVRChat.exe` へファイルやフォルダをドラッグ&ドロップすると、渡されたパスを起動引数として処理します。

画像拡張子のファイルが1枚以上指定された場合、それらをClipForVRChatの入力画像として順番に処理します。

画像扱いする拡張子:

- JPEG
- PNG
- WebP

画像以外のファイルやフォルダが指定された場合は、UIを起動せず公開鍵GPG暗号化を行います。

- 画像以外のファイル: `<元パス>.gpg` を作成する。
- フォルダ: フォルダ内容をzip化したデータを暗号化し、`<フォルダパス>.zip.gpg` を作成する。

画像と画像以外のパスが混在している場合は、画像以外のパスを先に暗号化し、画像ファイルだけを入力画像として処理します。

起動引数では `.json` 設定ファイルも画像以外のファイルとして暗号化対象にします。設定ファイルをGUIで開く操作は、起動済みウィンドウへのD&Dで扱います。

### CLIオプション

以下のオプションは起動ロック取得やGUI起動より前に処理します。

- `--version`: アプリ名とバージョンを表示して終了する。
- `--help`, `-h`: 対応しているCLIオプションを表示して終了する。

Windows配布exeは通常のGUIアプリとしてビルドするため、通常起動時にコンソールを表示しません。GUIサブシステムexeの仕様により、PowerShell、cmd、Git BashではCLI出力が次のプロンプト表示後に出る場合があります。

cmdなどのコードページ差で日本語ヘルプが文字化けしないよう、Windowsではコンソール出力に `WriteConsoleW` を使います。

### 初回起動

設定ファイルが存在しない状態で通常起動した場合は、最初に設定画面を表示します。

ユーザーが設定を保存したあと、起動時の入力を使って通常処理を続行します。

例:

- 引数なしで初回起動: 設定保存後、クリップボード画像を処理する。
- 画像ファイルを指定して初回起動: 設定保存後、その画像ファイルを処理する。

## 画像処理

### 縮小ルール

画像の横幅と高さがどちらも以下に収まるように縮小します。

```txt
2048x2048
```

縦横比は維持します。

すでに制限内の画像は拡大しません。

### 出力形式

出力形式は設定で選択できます。

初期値:

```txt
PNG
```

選択肢:

- PNG
- JPG

入力形式には依存せず、設定された出力形式で保存・投稿します。

### JPEG品質

JPEG品質は設定可能です。

初期値:

```txt
92
```

JPEG品質はJPG出力時だけ使用します。PNG出力時の設定画面では、JPEG品質が不要であることを表示します。

## ローカル出力

ローカル保存は設定でON/OFFできます。

ONの場合、縮小画像をファイルとして保存します。

### 出力先

出力先フォルダは設定可能です。

初期値:

```txt
./output
```

相対パスの場合は exe と同じフォルダを基準にします。

出力先フォルダ入力欄に `"` で囲われた文字列が貼り付けられた場合、保存時に前後の `"` を取り除きます。

## VRChat自動撮影

v0.1.8では、設定画面の「撮影処理」カテゴリからVRChat User CameraをOSCで操作し、構図ごとに撮影します。
`player_local` の basis は `manual` と `avatar_osc` を選べます。`avatar_osc` は専用アバターギミックからOSC Avatar Parametersを受信する経路で、標準OSCだけでは動きません。

`avatar_osc` を使う構図は、バッチ開始時の座標を固定せず、各構図のCamera Pose送信直前に最新のAvatarBeacon basisを再取得してworld座標へ変換します。

AvatarBeacon は `avatar_osc` basis の確認に使う汎用アバターギミックであり、ClipForVRChat専用ではありません。AvatarBeaconの元ファイルは別リポジトリで管理し、ClipForVRChatのRelease workflowでは外部Releaseの `AvatarBeacon_v0.0.1.unitypackage` を通常zipと分離版zipへ同梱します。Unity projectへimportすると `Assets/PoppoWorks/AvatarBeacon/...` になる形を想定します。Prefab構造とparameter仕様は `docs/avatarbeacon-spec.md` に記録します。

「機能 ON/OFF」カテゴリの自動定期撮影は既定OFFです。開始時撮影は既定ONですが、自動定期撮影の有効時に `avatar_osc` basisが新鮮な状態、またはフォールバックモードが有効な状態になるまで待機してから実行します。VRChat output logからworld/instance情報を読む設定がONの場合は、world metadataが安定するまで待ってから開始します。

自動撮影バッチ終了時は、復元と任意の待機位置移動のあとに `/usercamera/Lock=false`、`/usercamera/Flying=false` を送ります。待機位置移動は既定OFFです。VRChat公式OSCはAnchor ModeのDefault/Local/Worldを直接選択するendpointを公開していないため、アンカー固定解除は公開済みのCamera LockをOFFにして実機確認します。

### 撮影方式

- Stream方式: VRChat Stream CameraのSpout senderを内蔵の `spout-capture.exe` で受信し、静止画として保存します。通常利用者向けzip内の `ClipForVRChat.exe` では `spout-capture.exe` と `SpoutLibrary.dll` を本体に埋め込み、実行時に管理フォルダへ展開してからClipForVRChat本体が起動します。分離版zipでは両ファイルを `ClipForVRChat.exe` と同じフォルダに置きます。
- Photo方式: VRChat標準写真を撮影し、VRChat写真フォルダに保存された画像を検出して処理します。

Stream方式は主経路です。ffmpeg/gdigrabによるデスクトップやVRChatウィンドウの画面キャプチャは、v0.1.8の通常導線では使いません。

`spout-capture.exe` は、Spout/DirectX/OpenGL/DLLロードなどのWindowsネイティブ処理をClipForVRChat本体プロセスから隔離するための別プロセスです。送信元の列挙、単発または連続したフレームの受信、PNG保存、JSON応答、コラージュのフレーム入出力を担当します。設定ファイル、Webhook URL、履歴ファイル、診断パッケージを読み取らず、ネットワーク送信も行いません。

`SpoutLibrary.dll` はSpout2 SDKの実行時DLLです。`spout-capture.exe` がVRChat Stream CameraのSpout senderを列挙し、フレームを受信するために必要です。`spout-capture.exe` だけ、または `SpoutLibrary.dll` だけではStream方式は成立しません。

### 構図と座標系

構図は `world` または `player_local` の座標系を持ちます。

- `world`: `/usercamera/Pose` へ設定値をそのまま送信します。
- `player_local`: 手動保存したプレイヤー基準位置、または専用アバターギミックから受信した `avatar_osc` basis に対して、構図のローカル位置/回転を加算してから `/usercamera/Pose` へ送信します。

`avatar_osc` basisはバッチ開始時に固定せず、各 `player_local` 構図の `/usercamera/Pose` 送信直前に最新値を再取得して座標変換します。Streamの連続撮影セッションでも構図ごとに基準を更新し、撮影済みフレームはカメラの復元後に書き出せます。

標準OSCだけではローカルプレイヤーroot位置/Yawを自動取得できないため、`manual` basis は「現在位置をmanual基準に保存」で保存した手動基準位置を使います。`avatar_osc` basis は Head/avatar 基準であり、player root 基準そのものではありません。基準位置が未設定、または `avatar_osc` が未受信/鮮度切れの場合、`player_local` 構図は撮影失敗として扱います。

フォールバックモードでは、VRChat内にあらかじめ配置したローカルアンカーCameraを使うため、ClipForVRChatは `/usercamera/Pose` や個別Camera optionを送信しません。AvatarBeacon未受信時にフォールバックモードを自動ONにする設定と、AvatarBeacon受信復帰時に自動OFFにする設定を持ちます。どちらも既定OFFです。

### 同席ユーザーとメタデータ

自動撮影開始時に最新のVRChat output logを読み取り、同じインスタンスにいるユーザー情報を推定します。取得できた情報は、設定に応じて以下へ保存します。

- 画像と同じ場所のsidecar JSON
- Discord投稿本文
- PNG iTXt/eXIfまたはJPEG EXIF APP1の埋め込みメタデータ

sidecar JSONは撮影画像との紐づけの正本です。埋め込みメタデータの書き込みに失敗した場合も、可能な限りsidecar JSON、Discord投稿、履歴追加は継続し、警告をsidecar JSONと診断ログへ残します。履歴JSONは一覧表示と削除操作の索引として扱います。SQLiteなどのローカルDBはv0.1.8では使いません。

ユーザーIDは出力先ごとに独立した設定で制御します。画像埋め込みメタデータへユーザーIDを入れる設定は初期値OFFです。

### 出力名

初期サフィックス:

```txt
_2048
```

例:

```txt
image.png -> image_2048.png
image.jpg -> image_2048.jpg
```

初期設定では既存ファイルを上書きしません。

出力先がすでに存在する場合は連番を付与します。

```txt
image_2048.png
image_2048_2.png
image_2048_3.png
```

クリップボード画像の場合、保存ファイル名には処理時刻を含めます。

例:

```txt
clipboard_20260621_133132_2048.png
```

## 履歴

Discord投稿で取得した画像URLは履歴として保存します。

履歴ファイル:

```txt
history.json
```

配置場所:

- 設定ファイルと同じフォルダ。

履歴に保存する主な内容:

- URL
- サムネイル
- 元ファイル名
- ローカル出力先
- DiscordメッセージID
- Webhook ID/token
- 作成日時
- 結果表示からクリア済みかどうか
- Discord上で削除済みかどうか

結果画面のクリアボタンで表示を消した場合も、履歴からは削除しません。該当履歴にはクリア済みフラグを立てます。

アプリ起動時、現在の処理結果がない場合は、未クリアの履歴画像を結果欄に表示します。

## Discord投稿

Discord投稿には Discord Webhook を使います。

縮小済み画像を、設定されたWebhookへ投稿します。

投稿後、Webhookレスポンスから添付画像の直リンクURLを取得します。

QRコードURL検出がONの場合、画像内のQRコードを読み取ります。

- QRコードにURLが含まれている場合、Discord投稿本文にURL一覧を記載します。
- 1枚の画像に複数のQRコードURLがある場合、読み取れたURLをすべて記載します。
- QRコードにURL以外の文字列が含まれる場合、Discord投稿本文と結果画面には表示しません。
- QRコードが見つからない場合もエラーにはしません。

Discord投稿がONでWebhook URLが未設定または不正な場合は、設定画面でWebhook URLを設定するよう案内するエラーを表示します。

Discord上の画像削除は、Webhook投稿レスポンスから取得したメッセージIDを使ってWebhookメッセージを削除します。

古い履歴など、削除に必要なメッセージIDまたはWebhook情報がない場合は、Discord APIによる削除はできません。

## VRChat写真自動投稿

VRChat写真自動投稿をONにすると、指定した写真フォルダを監視します。

初期写真フォルダ:

```txt
%USERPROFILE%\Pictures\VRChat
```

起動後に新しく保存された対応画像を検知した場合、通常の画像処理と同じように縮小、ローカル保存、Discord投稿、履歴保存を行います。

対応形式:

- JPEG
- PNG
- WebP

監視対象は指定フォルダとそのサブフォルダです。

自動投稿専用Webhook URLを設定できます。

- 設定されている場合: 自動投稿専用Webhook URLへ投稿する。
- 未設定の場合: 通常のDiscord Webhook URLへ投稿する。

初期対応ではOSCイベントではなく、写真フォルダの定期スキャンで検知します。実際に保存された画像を確実に処理するためです。

スキャン間隔は設定画面で変更できます。初期値は2秒です。

## スクリーンショット自動投稿

スクリーンショット自動投稿をONにすると、指定したScreenshotsフォルダを監視します。初期値はOFFです。

初期Screenshotsフォルダ:

```txt
%USERPROFILE%\Pictures\Screenshots
```

起動後に新しく保存された対応画像を検知した場合、通常の画像処理と同じように縮小、ローカル保存、Discord投稿、履歴保存を行います。

スクリーンショット自動投稿専用Webhook URLを設定できます。

- 設定されている場合: スクリーンショット自動投稿専用Webhook URLへ投稿する。
- 未設定の場合: 通常のDiscord Webhook URLへ投稿する。

スキャン間隔はVRChat写真自動投稿とは別に設定できます。初期値は2秒です。

## クリップボード出力

### 1枚の場合

画像が1枚だけでDiscord投稿に成功した場合、設定がONなら投稿された画像URLを自動でクリップボードへコピーします。

ローカル保存とDiscord投稿が両方OFFの場合は、縮小後の画像データをクリップボードへ保持します。

### 複数枚の場合

複数画像を処理し、Discord投稿に成功した場合はURL一覧UIを表示します。

一覧要素をクリックすると、そのURLをクリップボードへコピーします。

ローカル保存とDiscord投稿が両方OFFで複数画像が指定された場合は、複数画像を直接クリップボードへ保持できないため、ローカル保存またはDiscord投稿をONにするか、1枚ずつ処理するよう案内するエラーを表示します。

## UI

UIは Wails で実装します。

### 全体レイアウト

ウィンドウ上部には常にヘッダーを表示します。

ヘッダー左側:

- アプリ名

ヘッダー右側:

- 使い方ボタン
- 情報ボタン
- 設定ボタン

使い方、情報、設定ボタンは通常画面、結果画面、エラー画面のどの状態でも押せるようにします。

各ボタンは初期画面では白で表示し、対応する画面を表示中は選択色で表示します。選択中のボタンを再度押すと初期画面へ戻ります。

バージョン情報はタイトルバーと情報画面に表示し、ヘッダーには表示しません。

### マルチカメラ

- 上部の「写真」「カメラ」「マルチカメラ」「自動化」の各タブから画面を切り替える。マルチカメラのプレビューと構図編集は通常画面内に表示する。Spout、順次撮影（1台）、画像を切り替えて使う。
- 写真画面からは選択したローカル画像、カメラ画面の「定期撮影の合成を編集」からは登録済みの配置を開く。出力は2〜7枠。画像がない枠にはプレビュー専用のグリッドを表示し、そのまま画像として書き出さない。
- 配置は写真用とカメラ用に分けて端末に保存する。上部タブで戻ったときは作業中の配置、編集中の構図、元に戻す履歴を復元する。別画面で変更した構図を古い下書きで上書きしない。
- 手動撮影・設定の保存中は画面の切り替えを止める。定期撮影は別タブやミニウィンドウでも継続する。マルチカメラを離れると送信元の監視、プレビューとアプリ側の合成映像の配信を停止する。VRChatのSpoutをオフにする指示は送らない。
- マルチカメラの定期撮影は「カメラ」と同じ `autoCapture.schedule` とタイマーを使う。撮影間隔（10〜86400秒）、初回待機、開始時撮影の設定、配置と撮影方式をまとめて保存する。停止しても配置は残す。「合成を解除」は配置と撮影方式を外し、通常の構図選択へ戻す。停止中に配置を適用しても開始しない。
- 開始時撮影は初回待機と準備が終わり次第実行する。以降は撮影の開始時刻を基準に次回を予約する。同期実行し、`skipIfPreviousBatchRunning` が有効なら撮影中に過ぎた予定を見送る。配置や撮影方式の変更だけでは次回時刻を変えない。間隔変更時も実行中の撮影を中断せず、初回待機や開始時撮影をやり直さない。
- `scheduledCollage` に枠・境界線・配置を保存する。ファイル名は残さない。`scheduledSpout` がなければ従来の順次撮影とし、枠ごとの構図IDだけを使う。重複する構図は1回だけ撮り、元の構図の有効状態は維持する。単一構図の「ためし撮り」に定期撮影の設定を適用しない。
- `scheduledSpout.mode` が `dolly` の場合は構図IDから毎回経路を作り、基準位置、バックアップ、高速撮影、暗転補正と「反対側の斜め」を反映する。必要なバックアップに失敗したら経路は置き換えない。撮影中に停止しても退避と飛行解除は実行し、アプリ終了時はカメラの解放を最大5秒待つ。
- `scheduledSpout.mode` が `senders` の場合は各枠に指定された送信元の新しい映像だけを受信する。AvatarBeaconやワールド情報は待たず、カメラや経路を操作しない。受信に失敗した回は出力せず、次回に再試行する。定期撮影は手動プレビュー用の入力を上書きしない。
- 画像とSpoutの単発出力は手動の処理設定、順次撮影と定期撮影は自動撮影の処理設定で履歴に追加する。Spout定期撮影は合成結果だけを保存する。自動投稿開始時と、投稿する画像の種類やSpoutの入力の変更時に確認する。確認中の撮影結果で保存済み設定を上書きしない。
- 固定Dollyは最大4視点を1組として扱う。5〜7視点は2組に分ける。高速撮影は任意で、切替を確認できなければ通常の待ち時間で再取得する。暗転補正は固定Dollyで遮蔽が疑われる枠を再撮影し、明るさの改善を確認した画像だけを採用する。追尾オフのStream順次撮影にはこの位置補正を適用しない。
- 一時Dollyと定期撮影はカメラの予約を共有する。撮影と退避を終えてからカメラを解放し、画像保存・投稿中の次回利用を許す。Spoutを使う定期撮影との併用時はStreamingを維持する。経路の読み込みと本体位置・飛行状態のOSC応答は別に扱う。送信前の古い応答から退避成功を推定しない。
- `--capture-session` は標準入力の `warmup`、`capture`、`finish` で受信と書き出しを分ける。`--collage-in` は入力ごとにプロセスを維持し、受信時刻とRGBAを本体に返す。`--collage-out` は本体から渡された合成結果を同じPCの `ClipForVRChat Collage` で配信する。自身の出力を入力の候補から除外する。

### 通常画面

通常画面は、画像処理の入口として機能する画面です。

左側または上側に大きなドロップ領域を表示します。

表示内容:

- 画像をドラッグ&ドロップできること
- 複数画像をまとめて処理できること
- `config.json` をドロップすると設定画面を開くこと
- クリップボード画像を処理するボタン

右側または下側に結果領域を表示します。

結果がない場合は「まだ処理結果はありません。」のように表示します。

引数なしで通常起動した場合は、クリップボード処理を自動実行せず、通常の初期画面を表示します。

結果領域の右上にはクリアボタンを表示します。クリアボタンを押すと、現在の結果表示を消します。

クリアボタンの横には履歴ボタンを表示します。履歴ボタンを押すと、画像履歴画面へ遷移します。

### 使い方画面

使い方ボタンを押すと、アプリの基本操作を説明する画面を表示します。

説明内容:

- 画像ファイルをドラッグ&ドロップして処理できること。
- 複数画像をまとめて処理できること。
- クリップボード画像を処理できること。
- 設定画面でローカル保存、Discord投稿、出力形式、出力先などを変更できること。
- Discord投稿にはWebhook URLが必要なこと。
- 結果サムネイルをクリックすると画像URLを再コピーできること。

使い方画面にはDiscord公式のWebhook説明ページへのリンクを表示します。

```txt
https://support.discord.com/hc/ja/articles/228383668-%E3%82%A6%E3%82%A7%E3%83%96%E3%83%95%E3%83%83%E3%82%AF%E3%81%AE%E3%81%94%E7%B4%B9%E4%BB%8B
```

リンクをクリックすると、既定のブラウザで開きます。

### URL一覧

URL一覧は以下の場合に表示します。

- 画像処理後にUIを表示する設定になっている場合。
- 複数画像を処理した場合。

結果表示はサムネイル画像中心にします。

- サムネイルをクリックすると、その画像URLをクリップボードへ再コピーします。
- 結果領域には「サムネイルをクリックすると画像URLをコピーできる」ことを明記します。
- URL文字列は主表示にしません。
- 結果が大量にある場合、スクロールは結果領域だけに発生させ、ドロップ領域やヘッダーは伸ばしません。
- サムネイル上にマウスを置くと、半透明オーバーレイで「クリックでURLをコピー」と表示します。

複数画像が入力された場合は、入力直後に全ファイル分の結果枠を表示します。

- 処理中の枠には処理中であることを表示します。
- 可能な範囲で円環状の進捗表示を出します。
- 各画像の処理完了後、その枠を結果サムネイルへ置き換えます。
- 結果領域上部に全体の処理件数と進捗バーを表示します。
- QRコードURL検出がONの場合、各結果サムネイル内に検出したURL一覧を表示します。
- 結果サムネイル内のQRコードURLをクリックすると、そのURLをクリップボードへコピーします。

### 設定画面

設定画面の詳細仕様は [`SETTINGS_SPEC.md`](SETTINGS_SPEC.md) で管理します。

この全体仕様では、設定画面が通常ユーザー向けの設定編集UIであり、`config.json` を直接編集しなくても機能ON/OFF、縮小処理、投稿処理、撮影処理、OSC、更新確認、自動起動を切り替えられることだけを規定します。カテゴリは左側の縦ナビゲーション、選択した設定は右側のペインに表示します。

通常の保存が成功した場合、設定画面に残り、選択中のカテゴリ、詳細設定画面、スクロール位置を維持します。設定画面から別画面へ移動するときやウィンドウを閉じるときに未保存変更がある場合は、保存、破棄、キャンセルを選べる確認を表示します。

### 更新通知

更新通知の表示仕様は [`SETTINGS_SPEC.md`](SETTINGS_SPEC.md) で管理します。

### 情報画面

情報画面には以下を表示します。

- プログラム名
- バージョン
- GitHub URL

GitHub URLをクリックすると、既定のブラウザでリポジトリを開きます。

情報画面にはOSSライセンス画面へ遷移するボタンを表示します。

### OSSライセンス画面

OSSライセンス画面には、アプリで使用しているOSSの一覧を表示します。

表示内容:

- OSS名
- ライセンス種別
- 著作権表記
- プロジェクトURL
- ライセンス本文

ClipForVRChat本体のライセンス表記もこの一覧に含めます。

URLコピー後、UI内に短いトーストを表示します。

```txt
コピーしました
```

### 画像履歴画面

画像履歴画面には、削除済み・クリア済みを含めたすべての履歴画像を表示します。

履歴画像は複数選択できます。

- Ctrlクリック: 個別に選択または選択解除。
- Shiftクリック: 直前の選択位置から範囲選択。

履歴画面上部には以下のボタンを表示します。

- 選択をDiscordから削除
- 削除済みURLの履歴を削除
- 閉じる

「選択をDiscordから削除」は、選択した履歴のDiscord投稿メッセージを削除します。履歴情報や元画像データは削除しません。

「削除済みURLの履歴を削除」は、履歴内のURLへアクセスできるか確認し、既に参照できないURLの履歴だけを履歴ファイルから削除します。

### 設定ボタン

通常の結果画面やエラー画面にも設定ボタンを表示します。

設定ボタンを押すと、現在使用中の設定ファイルを編集する設定画面を表示します。

### ファイルドラッグ&ドロップ

起動済みウィンドウへのファイルドラッグ&ドロップに対応します。

この節は起動済みウィンドウへのD&D仕様です。`ClipForVRChat.exe` へ直接D&Dされた起動引数は、「exeへのD&D/起動引数」の仕様に従って画像処理またはGPG暗号化へ分岐します。

`.json` 設定ファイルを1つだけドロップした場合:

- その設定ファイルを対象に設定画面を表示する。

画像ファイルを1枚以上ドロップした場合:

- 入力ファイルとして通常処理を実行する。
- 複数画像のドロップにも対応する。

画像ファイルと設定ファイルが混在している場合:

- 処理せず、設定編集と画像処理を分けるよう案内するエラーを表示する。

ドロップ対象はアプリウィンドウ全体とします。

ドラッグ中は半透明オーバーレイを表示し、ドロップ可能であることを案内します。

### 画面遷移

主な画面遷移:

```txt
通常起動
  -> 設定ファイルなし: 設定画面
      -> 保存: 起動時入力で通常処理
  -> 設定ファイルあり: 入力を処理
      -> 結果あり: 結果画面
      -> エラーあり: エラー表示

設定ボタン
  -> 設定画面

情報ボタン
  -> 情報画面

使い方ボタン
  -> 使い方画面

履歴ボタン
  -> 画像履歴画面

画像D&D
  -> 通常処理
      -> 結果画面またはエラー表示

config.json D&D
  -> 設定画面
```

### アイコン

アプリアイコンはWailsのデフォルトを使わず、プロジェクト専用のアイコンを使います。

デザイン方針:

- 淡い青の角丸背景
- 白い画像アイコン
- 紫系のクリップボードアイコン
- VRChat用途でも過度に主張しない、ツールらしい見た目

アイコンは高解像度の元画像から複数サイズを生成します。

生成対象:

- `build/appicon.png`
- `build/icons/appicon-16.png`
- `build/icons/appicon-24.png`
- `build/icons/appicon-32.png`
- `build/icons/appicon-48.png`
- `build/icons/appicon-64.png`
- `build/icons/appicon-128.png`
- `build/icons/appicon-256.png`
- `build/icons/appicon-512.png`
- `build/icons/appicon-1024.png`

## 設定

設定はJSONで保存します。

初期配置:

```txt
config.json
```

ファイルは exe と同じ場所に置きます。

通常ユーザーは設定UIから編集します。JSONはデバッグしやすいよう、読みやすく安定した構造にします。

### 設定例

```json
{
  "image": {
    "maxWidth": 2048,
    "maxHeight": 2048,
    "maxInputMb": 32,
    "suffix": "_2048",
    "outputFormat": "png",
    "overwrite": false,
    "jpegQuality": 92,
    "outputDirectory": "./output"
  },
  "output": {
    "saveLocal": true,
    "uploadDiscord": false,
    "showUi": "auto",
    "copySingleUrlToClipboard": false,
    "deleteOutputOnHistoryPurge": true,
    "detectQrCodeUrls": false
  },
  "discord": {
    "webhookUrl": ""
  },
  "autoPhoto": {
    "enabled": false,
    "photoDirectory": "%USERPROFILE%\\Pictures\\VRChat",
    "webhookUrl": "",
    "scanIntervalSeconds": 2
  },
  "screenshotAutoPost": {
    "enabled": false,
    "screenshotDirectory": "%USERPROFILE%\\Pictures\\Screenshots",
    "webhookUrl": "",
    "scanIntervalSeconds": 2
  },
  "update": {
    "checkEnabled": true,
    "notificationEnabled": true
  },
  "autoCapture": {
    "osc": {
      "vrcHost": "127.0.0.1",
      "vrcInPort": 9000,
      "appOutPort": 9001,
      "poseFreshnessSec": 3,
      "forward": {
        "enabled": false,
        "mode": "all",
        "targets": []
      }
    },
    "playerLocal": {
      "basisPose": {
        "position": {
          "x": 0,
          "y": 0,
          "z": 0
        },
        "rotation": {
          "x": 0,
          "y": 0,
          "z": 0
        }
      },
      "basisSource": "avatar_osc",
      "avatarOsc": {
        "parameterPrefix": "avatar_beacon",
        "positionScale": 1000,
        "invertMagnitude": true,
        "positiveFlagThreshold": 0,
        "maxAbsPosition": 10000,
        "maxAbsForward": 2000,
        "freshnessSec": 3
      },
      "calibrated": false
    },
    "schedule": {
      "enabled": false,
      "captureIntervalSec": 300,
      "initialDelaySec": 0,
      "skipIfPreviousBatchRunning": true,
      "captureOnStart": true,
      "maxBatches": 0
    },
    "capture": {
      "mode": "stream",
      "concurrentMode": "sequential",
      "requestedCameraCount": 1,
      "multiBackend": "dolly_multi",
      "fallbackToSequential": true,
      "preplacedLocalAnchor": false,
      "autoEnablePreplacedLocalAnchor": false,
      "autoEnablePreplacedLocalAnchorAfterMinutes": 5,
      "autoDisablePreplacedLocalAnchor": false,
      "openCameraBeforeBatch": false,
      "closeCameraAfterBatch": false,
      "autoLevelRollBeforeShot": true,
      "settleDelayMs": 1500,
      "buttonReleaseDelayMs": 200
    },
    "stream": {
      "spoutHelperPath": "spout-capture.exe",
      "spoutSenderName": "",
      "spoutAutoSelect": true,
      "captureTimeoutMs": 10000,
      "startDelayMs": 1000,
      "recoveryOnDelayMs": 800,
      "recoveryOffDelayMs": 300,
      "recoveryRestartDelayMs": 1200,
      "debugRecordingEnabled": false,
      "debugFrameCount": 8,
      "legacyFfmpegPath": "ffmpeg"
    },
    "restore": {
      "enabled": true,
      "preferSnapshot": true,
      "snapshotFreshnessSec": 10,
      "modeDelayMs": 150,
      "fallback": {
        "mode": 0,
        "streaming": false,
        "smoothMovement": true,
        "restorePose": false,
        "pose": {
          "position": {
            "x": 0,
            "y": 0,
            "z": 0
          },
          "rotation": {
            "x": 0,
            "y": 0,
            "z": 0
          }
        },
        "zoom": 45,
        "exposure": 0,
        "focalDistance": 1.5,
        "aperture": 15,
        "hue": 120,
        "saturation": 100,
        "lightness": 50,
        "lookAtMeXOffset": 0,
        "lookAtMeYOffset": 0,
        "flySpeed": 3,
        "turnSpeed": 1,
        "smoothingStrength": 5,
        "photoRate": 1,
        "duration": 2,
        "showUiInCamera": false,
        "lock": false,
        "localPlayer": true,
        "remotePlayer": true,
        "environment": true,
        "greenScreen": false,
        "lookAtMe": false,
        "autoLevelRoll": true,
        "autoLevelPitch": false,
        "flying": false,
        "triggerTakesPhotos": false,
        "dollyPathsStayVisible": false,
        "cameraEars": false,
        "showFocus": false,
        "rollWhileFlying": false,
        "orientationIsLandscape": true
      }
    },
    "idle": {
      "enabled": false,
      "view": {
        "id": "idle",
        "name": "待機位置",
        "enabled": true,
        "sortOrder": 0,
        "coordinateSpace": "player_local",
        "pose": {
          "position": {
            "x": 0,
            "y": -5,
            "z": 0
          },
          "rotation": {
            "x": 0,
            "y": 0,
            "z": 0
          }
        },
        "zoom": 45,
        "exposure": 0,
        "settleDelayMs": 0,
        "captureDelayMs": 0,
        "calibrated": false
      }
    },
    "output": {
      "directory": "%USERPROFILE%\\Pictures\\VRChat\\VRC-AutoCapture",
      "imageFormat": "png",
      "filenameTemplate": "{timestamp_local}_{batch_id}_{shot_index}_{view_name}_{mode}.{ext}",
      "writeSidecarJson": true,
      "writeExif": true,
      "writeUserListToExif": true,
      "writeUserIdsToExif": false
    },
    "presence": {
      "watchOutputLog": true,
      "outputLogDirectory": "%USERPROFILE%\\AppData\\LocalLow\\VRChat\\VRChat",
      "includeUserIdsInSidecar": true,
      "includeUserIdsInDiscord": false,
      "includeDisplayNamesInDiscord": false
    },
    "discord": {
      "enabled": false,
      "webhookUrl": "",
      "postMode": "shot",
      "includeImages": true
    },
    "views": [
      {
        "id": "front",
        "name": "正面",
        "enabled": true,
        "sortOrder": 0,
        "coordinateSpace": "player_local",
        "pose": {
          "position": {
            "x": 0,
            "y": 0,
            "z": 1
          },
          "rotation": {
            "x": 0,
            "y": 180,
            "z": 0
          }
        },
        "zoom": 45,
        "exposure": 0,
        "lookAtMe": true,
        "localPlayer": true,
        "remotePlayer": true,
        "environment": true,
        "settleDelayMs": 0,
        "captureDelayMs": 0,
        "calibrated": false
      }
    ]
  }
}
```

### UI表示モード

設定値:

- `auto`
- `always`
- `never`

`auto` の挙動:

- 1枚の投稿URLコピー成功時: UIを表示しない。
- 複数の投稿URLがある場合: URL一覧UIを表示する。
- エラー時: UIまたはダイアログで案内する。

## エラーメッセージ方針

エラーは、何が起きたかだけでなく、ユーザーが次に何をすべきかも含めます。

例:

- クリップボードに画像がない: `クリップボードに画像がありません。画像をコピーしてから再実行するか、画像ファイルを exe にドラッグしてください。`
- 複数画像をクリップボードへ直接出力できない: `複数画像はクリップボードへ直接保持できません。ローカル保存またはDiscord投稿をONにするか、1枚ずつ処理してください。`
- Webhook URL未設定: `Discord投稿がONですがWebhook URLが未設定です。設定画面でWebhook URLを設定してください。`

## 未決定事項

- アニメーション画像を拒否するか、先頭フレームだけ扱うか。
- クリップボードへ画像データを戻すときにアルファをどこまで保持できるか。

## Release

GitHub Release の通常利用者向けWindows配布物は、単一化したexe、署名、説明書をまとめたzipです。

- `ClipForVRChat-vX.Y.Z-windows-amd64.zip`

通常利用者向けzipには以下を含めます。

- `ClipForVRChat.exe`
- `ClipForVRChat-vX.Y.Z-windows-amd64.exe.asc`
- `Release-signing-public-key.url`
- `README.md`
- `LICENSE`
- `AvatarBeacon_v0.0.1.unitypackage`

zip内の `ClipForVRChat.exe` には、Stream Camera(Spout)受信用のWindows helperである `spout-capture.exe` と、その実行時依存DLLである `SpoutLibrary.dll` を埋め込みます。
実行時は管理フォルダへhash検証付きで展開し、helperを別プロセスとして起動します。

GitHub Release には、通常利用者向けzip内の `ClipForVRChat.exe` を検証するための署名も添付します。

- `ClipForVRChat-vX.Y.Z-windows-amd64.exe.asc`

GitHub Release には、検証・切り分け用の分離版zipも添付します。

- `ClipForVRChat-vX.Y.Z-windows-amd64-separated.zip`

分離版zipには以下を含めます。

- `ClipForVRChat.exe`
- `spout-capture.exe`
- `SpoutLibrary.dll`
- `Spout2-LICENSE.txt`
- `Release-signing-public-key.url`
- `README.md`
- `LICENSE`
- `AvatarBeacon_v0.0.1.unitypackage`

分離版zipで `spout-capture.exe` または `SpoutLibrary.dll` が欠けている場合は、v0.1.8のStream方式として不完全です。

AvatarBeaconの配布packageは別リポジトリのReleaseから取得し、ClipForVRChatのGitHub Release公開Assetとしては添付せず、通常zipと分離版zipの中に含めます。
Release workflowは同じAvatarBeacon Releaseの `.unitypackage.asc` も取得し、`release-signing@hato.life` の公開鍵fingerprint `BE40 AA8D 082F 493F 613B C072 21DC 3486 1B40 E77D` とUIDを確認してから `gpg --verify` します。署名検証に失敗したAvatarBeacon packageは配布zipへ同梱しません。

- `AvatarBeacon_v0.0.1.unitypackage`

安全性確認の観点:

- `spout-capture.exe` のソースは `tools/spout-capture/main.cpp`、ビルド設定は `tools/spout-capture/CMakeLists.txt` で管理します。
- Spout2はBSD 2-Clause Licenseの `SpoutLibrary` を使用し、GPL-3.0のSpoutRecorder由来コードをコピー、リンク、派生利用しません。
- `spout-capture.exe` はClipForVRChat本体からタイムアウト付きで起動されるCLI helperで、常駐サービスや自動起動項目として登録しません。
- `spout-capture.exe` はネットワーク送信を行いません。Spout、指定されたPNG、標準入出力を使います。コラージュの配信中はローカルのSpout送信元を作成します。
- Release確認では、GitHub Release本文が `RELEASE_NOTES.md` から作成されること、Release添付ファイルが通常利用者向けzip、単一exe署名asc、分離版zipの3種類だけであること、各zip内に署名検証済みの `AvatarBeacon_v0.0.1.unitypackage` が含まれること、AvatarBeacon source zipや不要なSpoutRecorder由来ファイル、デバッグ成果物が含まれないことを確認します。

Release asset にはsha256、個別exe、build metadataを添付しません。

PGP署名を検証する利用者向け説明では、Release assetに同梱または案内された公開鍵だけを信頼根拠にしません。
`release-signing@hato.life` の公開鍵fingerprint `BE40 AA8D 082F 493F 613B C072 21DC 3486 1B40 E77D` を、READMEや公式配布ページなどRelease assetとは別の信頼経路で照合するよう案内します。
`Good signature` は、信頼済みfingerprintの公開鍵で検証した場合に限り、その鍵で署名されたexeとして扱います。

成果物ファイル名にはバージョンを含めます。

例:

```txt
ClipForVRChat-vX.Y.Z-windows-amd64.zip
ClipForVRChat-vX.Y.Z-windows-amd64.exe.asc
ClipForVRChat-vX.Y.Z-windows-amd64-separated.zip
```
