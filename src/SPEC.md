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
- 複数画像のときは「写真」で対象を選んでURLをまとめてコピーできるようにする。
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

最終正常値の位置・向き・受信時刻をメモリ内で保持します。受信が設定秒数を超えて途切れた場合や不完全・不正な値を受信した場合、保持値があれば `status=last_known`、`fresh=false` を返します。撮影開始、構図ごとの再取得、カメラ移動とDollyの準備に使い、新たな動きとして追尾は開始しません。正常な値が届くと自動で更新します。アバターだけが変わった場合は各軸のサンプルを破棄し、直前の完全な値を保ちます。ログからワールド・インスタンスの変更を検出した場合、デコード設定が変わった場合、アプリを終了した場合は保持値を破棄します。位置を一度も受信していない状態では仮の座標を使いません。

ローカルのOSC受信を開始した後、同一PCからアバターのパラメーターが届いてもAvatarBeaconの正常値がそろわない場合は、起動時に最大3回、VRChatのOSCQueryで現在値の取得を試みます。ログ監視が有効で、現在のワールドとローカルのサービス名・ポートを確認できる場合に限ります。照会先はループバックに固定し、プロキシ・リダイレクトは使用しません。ホスト情報の照合後、標準の符号込み6軸をまとめて検証します。新しいOSCや接続の変更があれば応答を破棄します。初回の正常値がないときは「接続」の「もう一度確認する」でも照会します。画面の定期更新、手動基準、ATG、独自の接頭辞、既に正常値がある場合は照会しません。

AvatarBeacon は `avatar_osc` basis の確認に使う汎用アバターギミックであり、ClipForVRChat専用ではありません。AvatarBeaconの元ファイルは別リポジトリで管理し、ClipForVRChatのRelease workflowでは外部Releaseの `AvatarBeacon_v0.0.1.unitypackage` を通常zipと分離版zipへ同梱します。Unity projectへimportすると `Assets/PoppoWorks/AvatarBeacon/...` になる形を想定します。Prefab構造とparameter仕様は `docs/avatarbeacon-spec.md` に記録します。

「機能 ON/OFF」カテゴリの自動定期撮影は既定OFFです。開始時撮影は既定ONですが、AvatarBeaconが必要な構図では現在値、最後の正常値、またはフォールバックモードが使える状態まで待ちます。VRChat output logからworld/instance情報を読む設定がONの場合は、world metadataが安定するまで待ってから開始します。

自動撮影バッチ終了時は、復元と任意の待機位置移動のあとに `/usercamera/Lock=false`、`/usercamera/Flying=false` を送ります。待機位置移動は既定OFFです。VRChat公式OSCはAnchor ModeのDefault/Local/Worldを直接選択するendpointを公開していないため、アンカー固定解除は公開済みのCamera LockをOFFにして実機確認します。

### 定期撮影で似た写真を省く

- `autoCapture.similarity` は通常カメラとマルチカメラに共通。既定では変化が2%未満の画像の保存とDiscord投稿を省き、該当するPhoto原本をごみ箱へ移す。旧設定で未指定の項目にも同じ既定値を使う。手動・テスト撮影、手動合成、写真フォルダ監視には適用しない。
- カメラとマルチカメラで、最後に保存・投稿に成功した画像を撮影対象と出力先別に記憶する。見送った画像で更新しない。初回、構図・配置・撮影方式・送信元・出力条件の変更、検知できたワールドやインスタンスの移動で比較をやり直す。間隔変更やプレイヤーの追尾では維持する。設定に重複する構図IDがあれば個別画像の比較を行わない。
- 0%では画像サイズと復号した画素を照合する。正の値なら、画像の表示範囲を枠ごとに最大96列×54行に区切る。区画の平均RGBAの各成分の差の絶対値の最大を `d` とし、`d < 16` は無視する。
- 枠ごとに、`d >= 16` の区画の割合を `A`、それらを `min((d/128)², 1)` で重み付けした合計を全区画数で割った値を `W` とする。ともに百分率で表し、`max(W, A/8)` を判定に使う。これにより小さな色の揺れを抑えつつ、既定値では弱い変化でも枠の16%以上に広がれば残す。合成画像は全枠が指定値未満のときだけ見送る。
- 診断ログの `similarity check` は、画像の投稿判断がある場合は投稿時、それ以外は保存時の比較について、判定値が最大の枠番号と値、全枠のうち最大の変化面積、設定値、保存・投稿の見送り結果を記録する。画像や投稿本文はこの記録に含めない。
- 投稿だけを省く場合はローカルに保存する。両方を省く場合も、前回の保存先に同じファイルが存在し、今回の投稿が不要な場合だけ保存を見送る。投稿失敗は投稿済みとして記録しない。本文の変更、テキストのみの通知、検出したQRのURLは保護する。
- 順次撮影では個別に見送った画像も今回の合成に使う。Streamでは専用の一時フォルダを合成後に片付ける。保存を見送った画像の履歴、サムネイル、メタデータは追加しない。全画像の見送りも通常の待機へ戻す。
- Photo方式の原本移動は保存と投稿を見送り、かつ原本移動が有効な場合だけ行う。0%では完全一致、正の値では重み付け前の変化面積 `A` も指定値未満であることを求め、色の差の重み付けだけで原本の移動対象を増やさない。シャッター前後に写真フォルダを確認し、新規の候補が1つで、標準名の時刻・サイズ・形式と実ファイルが一致する場合に限る。出力先、リンク、走査エラー・上限到達、候補の増加、撮影失敗、中断時は対象外。合成・投稿後に設定、今回と前回のファイルの同一性と内容を再確認し、Windowsの固定ドライブ上で [ITransferSource::RecycleItem](https://learn.microsoft.com/en-us/windows/win32/api/shobjidl_core/nf-shobjidl_core-itransfersource-recycleitem) を使う。完全削除への切り替えは行わない。

### 撮影方式

- Stream方式: VRChat Stream CameraのSpout senderを内蔵の `spout-capture.exe` で受信し、静止画として保存します。通常利用者向けzip内の `ClipForVRChat.exe` では `spout-capture.exe` と `SpoutLibrary.dll` を本体に埋め込み、実行時に管理フォルダへ展開してからClipForVRChat本体が起動します。分離版zipでは両ファイルを `ClipForVRChat.exe` と同じフォルダに置きます。
- Photo方式: VRChat標準写真を撮影し、VRChat写真フォルダに保存された画像を検出して処理します。

Stream方式は主経路です。ffmpeg/gdigrabによるデスクトップやVRChatウィンドウの画面キャプチャは、v0.1.8の通常導線では使いません。

`spout-capture.exe` は、Spout/DirectX/OpenGL/DLLロードなどのWindowsネイティブ処理をClipForVRChat本体プロセスから隔離するための別プロセスです。送信元の列挙、単発または連続したフレームの受信、PNG保存、JSON応答、コラージュのフレーム入出力を担当します。設定ファイル、Webhook URL、履歴ファイル、診断パッケージを読み取らず、ネットワーク送信も行いません。

`SpoutLibrary.dll` はSpout2 SDKの実行時DLLです。`spout-capture.exe` がVRChat Stream CameraのSpout senderを列挙し、フレームを受信するために必要です。`spout-capture.exe` だけ、または `SpoutLibrary.dll` だけではStream方式は成立しません。

### 通常のStream撮影で構図が変わらないとき

- 通常のStream定期撮影で同じ回の先頭から0.5 m以上離れた構図を含むとき、内蔵のSpout受信機は先頭画像と後続画像を64×36点で比較します。平均の色差が2以下で、色差が12を超える点が3%以下なら `sameAsFirst` を返します。位置の応答がなくすべての画像がほぼ同じなら、その回の出力を止めて再撮影を試します。
- まばたきや背景の小さな動きで色差が大きくなる場合に備え、16×9区画の平均色と明暗の分布も比較します。この判定を使うのは3枚以上で先頭から1 m以上離れた構図を含み、指定位置の25 cm以内に到着した応答がなく、未応答または50 cmを超えるずれがある場合だけです。通常はすべての画像が先頭とほぼ同じか、同じ配置と判定されたときに使います。アプリで退避した後の定期撮影に限り、4枚以上で異なる画像が1枚だけの場合も、先頭と一致した画像の中に1 m以上離れた位置を指定したものがあれば対象にします。再撮影には同じ退避経路の確認が必要です。
- 追尾で再移動しても1.5 mを超えるずれが残り画像を取得できなかった枠も、アプリがDollyの退避経路を設定しているときは再撮影を試みます。通常の `VRCSender1` のセッションが対象です。固定位置、合成、他の送信元や通信・保存の失敗を理由に経路を変更しません。
- 同一PCのVRChatをログとOSCQueryで照合し、Spout配信中・経路非表示・Dolly停止中であることを確認します。今回書き出した経路が頭の約100 m下にある同一の2点で、退避用のレンズ設定・時間などと一致した場合に限り、Dolly（VRC+）で1台を構図ごとに移動します。撮影後や中断時には退避経路を読み戻します。元からあるファイルは消しません。前に保持した同一内容の控えがある場合だけ、今回の書き出しで生成した重複を整理します。
- 各移動では位置と向きの新しい応答を待ちます。位置差が5 cm以内、各軸の角度差が1.5度以内で90 ms以上安定してから撮影します。追尾オンの向きは移動前の頭の位置から計算します。追尾オフの指定位置を変えません。撮影用の位置は再生指示から確認します。到着待ちが時間切れになり、停止と待機を確認できた場合だけ、1組につき1回まで構図を再計算します。退避先の一致応答は今回の経路読み込み時にだけ届く場合もあるため、退避に限り読み込みから確認します。撮影後は停止指示の即時応答と、その後の停止通知を区別します。
- 構図や経路を確認できない場合は、その回の保存・投稿を見送り、次の定期撮影を継続します。再撮影が成功した場合に限り、撮り直した画像を前回の同じ構図と比較します。

### 構図と座標系

構図は `world` または `player_local` の座標系を持ちます。

- `world`: `/usercamera/Pose` へ設定値をそのまま送信します。
- `player_local`: 手動保存したプレイヤー基準位置、または専用アバターギミックから受信した `avatar_osc` basis に対して、構図のローカル位置/回転を加算してから `/usercamera/Pose` へ送信します。

`avatar_osc` basisはバッチ開始時に固定せず、各 `player_local` 構図の `/usercamera/Pose` 送信直前に最新値を再取得して座標変換します。Streamの連続撮影セッションでも構図ごとに基準を更新し、撮影済みフレームはカメラの復元後に書き出せます。

標準OSCだけではローカルプレイヤーroot位置/Yawを自動取得できないため、`manual` basis は「現在位置をmanual基準に保存」で保存した手動基準位置を使います。`avatar_osc` basis は Head/avatar 基準であり、player root 基準そのものではありません。手動基準が未設定のときや、`avatar_osc` の現在値も最後の正常値もないときは、その基準で `player_local` 構図を撮影できません。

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

複数の投稿URLがある場合は「写真」で対象を選び、「URLをまとめてコピー」で取得できるURLを改行区切りでコピーします。

ローカル保存とDiscord投稿が両方OFFで複数画像が指定された場合は、複数画像を直接クリップボードへ保持できないため、ローカル保存またはDiscord投稿をONにするか、1枚ずつ処理するよう案内するエラーを表示します。

## UI

UIは Wails で実装します。

### 全体レイアウト

通常のウィンドウは初期サイズを1280×860とし、画面が小さい場合は幅と高さを調整します。左側のサイドバーと右側の作業領域を分けます。

- 「写真」「カメラ」「マルチカメラ」「自動化」を直接切り替え、現在の画面を強調します。クリップボード取り込み、ミニウィンドウ、設定・使い方、接続状態も同じナビゲーションから操作します。
- 幅980px以上ではサイドバーを折りたたむことができます。開閉状態は端末内に保存します。幅980px未満では上部の横並びに切り替え、幅590px以下では主要なタブと補助操作を2段に分けます。横幅が変わっても開閉の設定は維持します。
- 通常幅のサイドバーには、定期撮影に共通の残り時間を表示します。画面内で確認できるときは省きます。「接続」には接続状態と案内、送受信の記録をまとめます。ミニウィンドウは独立した小さな表示を使います。
- 作業領域の上に更新通知や投稿先の警告を表示します。「自動化」の「届いた画像の扱い」では2種類の定期撮影を、「カメラ」の下部では通常の定期撮影を開始・停止できます。コピーや保存の通知がボタンの操作を妨げないようにします。
- ライトとダークの配色を切り替え、キーボードで操作中のフォーカスと選択中の画面を区別します。バージョン情報はタイトルバーと情報画面で確認できます。

「接続」では写真カメラのモードと配信状態を別々に扱います。OSCの各信号とSpout映像受信は各15秒、送信元の一覧確認は30秒を目安に表示します。Stream方式や定期Spout撮影では `/usercamera/Mode` が0でも「カメラが閉じています」と断定しません。送信元の検出、配信オン、映像受信を区別します。保存済みプレビューの再描画は映像受信に含めません。

### カメラ

予想図は頭を原点とした立体の人型を使います。カメラの位置・回転・画角と、自分・環境の表示指定を反映します。

構図の一覧から編集対象を選び、配置図のドラッグまたは数値入力で位置を調整します。予想図やためし撮りの結果は数値入力欄の近くに表示し、配置図に重ならないようにします。配置図の表示倍率を変えても実際の距離は変えません。撮影間隔の変更、開始・停止と次の撮影までの時間を画面下にまとめます。

### マルチカメラ

- 「マルチカメラ」タブから直接開く。マルチカメラのプレビューと構図編集は通常画面内に表示する。Spout、順次撮影（1台）、画像を切り替えて使う。
- 初回は有効な構図を割り当て、単発撮影、出力先、経路のバックアップを表示する。撮影の詳細、送信元、拡大・位置調整、境界線、縦横比、配置の保存・読込は必要なときに開く。
- 単発撮影、画像合成、配信と新たに適用する定期撮影では「自動化」の画像サイズ上限から合成サイズを算出する。縦横比を保ち、合成処理の短辺64px以上、長辺4096px以下、面積4096×2160px以下に収める。上限の変更は適用済みの配置にも反映する。配置の読み込みと取り消しでは以前の上限を復元しない。
- 「定期撮影を設定」で「自動化」へ移動し、編集中の配置を使える。「届いた画像の扱い」のカメラとマルチカメラの行頭のスイッチで各撮影を開始・停止する。別の定期撮影欄には同じスイッチを置かない。表の下端に共通の撮影間隔と残り時間を示し、初回や配置の設定は「詳細」で開く。適用中の配置と編集中の配置を区別し、画面を移動しただけでは定期撮影を変更しない。
- プリセット変更時は全枠、分割・削除時は形が変わった枠を中央に戻す。保存した配置の読込時は指定位置を保つ。「全枠を中央に戻す」は素材・構図・拡大率を変えず、取り消しを可能にする。
- 写真画面からは選択したローカル画像、カメラ画面の「定期撮影の合成を編集」からは登録済みの配置を開く。出力は2〜7枠。画像がない枠にはプレビュー専用のグリッドを表示し、そのまま画像として書き出さない。
- 配置は写真用とカメラ用に分けて端末に保存する。別のタブから戻ったときは作業中の配置、編集中の構図、元に戻す履歴を復元する。別画面で変更した構図を古い下書きで上書きしない。
- 手動撮影・設定の保存中は画面の切り替えを止める。定期撮影は別タブやミニウィンドウでも継続する。マルチカメラを離れると送信元の監視、プレビューとアプリ側の合成映像の配信を停止する。VRChatのSpoutをオフにする指示は送らない。
- `autoCapture.schedule` の撮影間隔（10〜86400秒）、初回待機、開始時撮影と次回時刻を共通にする。`autoCapture.schedule.enabled` と `multiCamera.schedule.enabled` は独立し、エラー、結果と類似判定の履歴も分ける。「詳細」の「両方を開始」は投稿確認と設定保存を1回で行う。停止中の保存では開始しない。停止しても配置は残り、「詳細」から解除できる。
- 旧版で間隔が違う場合は、稼働中の対象の設定を引き継ぐ。両方稼働中なら間隔と初回待機はそれぞれ長い方、開始時撮影は両方が有効なときだけ、重複時のスキップはどちらかが有効なら有効、回数の上限は指定があるうち小さい方を使う。どちらも停止していればカメラの設定を使う。保存時は互換性のため両方に同じ時刻設定を記録する。
- `multiCamera` がない旧設定では、`scheduledCollage` がある場合だけマルチカメラに元のタイマーと処理設定を引き継ぎ、カメラを停止する。配置がない場合はカメラを引き継ぎ、マルチカメラを停止する。読み込みだけでは設定ファイルを変更しない。
- 各回の開始時に対象を決め、同じ時刻に予約する。両方の準備ができたらマルチカメラを先に撮り、カメラ解放後に通常撮影を始める。片方が準備できない場合でも他方は動く。画像の保存・投稿は並行できる。共通の残り時間を表示し、撮影中は順番待ちより撮影中の表示を優先する。途中でオンにした対象は次回から加わる。片方をオフにしても他方を止めず、待機中の予約は対象ごとに取り消す。ミニウィンドウでも対象を切り替えられる。
- 開始時撮影は初回待機と準備が終わり次第実行する。以降は撮影の開始時刻を基準に次回を予約する。同期実行し、`skipIfPreviousBatchRunning` が有効なら撮影中に過ぎた予定を見送る。配置や撮影方式の変更だけでは次回時刻を変えない。間隔変更時も実行中の撮影を中断せず、初回待機や開始時撮影をやり直さない。
- `scheduledCollage` に枠・境界線・配置を保存する。ファイル名は残さない。`scheduledSpout` がなければ順次撮影とし、枠ごとの構図IDだけを使う。重複する構図は1回だけ撮り、元の構図の有効状態は維持する。単一構図の「ためし撮り」に定期撮影の設定を適用しない。
- `scheduledSpout.mode` が `dolly` の場合は構図IDから毎回経路を作り、基準位置、バックアップ、高速撮影、暗転補正と「反対側の斜め」を反映する。必要なバックアップに失敗したら経路は置き換えない。撮影中に停止しても退避と飛行解除は実行し、アプリ終了時はカメラの解放を最大5秒待つ。
- `scheduledSpout.mode` が `senders` の場合は各枠に指定された送信元の新しい映像だけを受信する。AvatarBeaconやワールド情報は待たず、カメラや経路を操作しない。受信に失敗した回は出力せず、次回に再試行する。定期撮影は手動プレビュー用の入力を上書きしない。
- 画像とSpoutの単発出力には手動の処理設定、単発の順次撮影にはカメラの処理設定を使う。定期撮影は行別に縮小・Discord投稿・URLコピー・QR読み取りを設定する。端末への保存は常に有効で、保存先・投稿先・画像サイズ上限・類似画像の扱いは共通とする。Spout定期撮影は合成結果だけを保存する。自動投稿開始時と、投稿する画像の種類やSpoutの入力の変更時に確認する。確認中の撮影結果で保存済み設定を上書きしない。
- 固定Dollyは最大4視点を1組として扱う。5〜7視点は2組に分ける。高速撮影は任意で、切替を確認できなければ通常の待ち時間で再取得する。暗転補正は固定Dollyで遮蔽が疑われる枠を再撮影し、明るさの改善を確認した画像だけを採用する。別の枠に十分な明るさがある場合に、暗い単色の遮蔽も再確認する。表示範囲のサンプルが1024点以上、平均輝度40未満、標準偏差1未満、RGB各成分の最大と最小の差が4以下のときが対象。追尾オフのStream順次撮影にはこの位置補正を適用しない。
- 元の枠、同じ位置での2枚、最初の斜め上への補正後の2枚がいずれもほぼ黒い場合（1024点以上、平均輝度3未満、暗い点が99%以上、標準偏差2未満）、新しい頭位置が撮影方向にあるときに限り、元の撮影軸に沿って最大1.1 mだけ近づけて再確認する。頭まで50 cm以上を残す。元の構図やレンズは変更しない。補正後の2枚とも改善を確認できなければ元画像のまま保存・投稿の設定と類似判定に渡す。
- 高速指定の一時経路では4視点以内でも暗転補正時に受信機を再利用する。補正後の受信差が100 msを超えた場合は、全視点が同じ経路上にあり、元の暗い画像を保持した枠がなければ、全枠をまとめて再受信する。より新しく受信差も短い組で、明るさと構図を全枠で確認できた場合のみ置き換える。
- 固定Dollyでワールド座標を指定し、再生後に5 cmを超えるずれを観測した場合は、受信要求の前に最大2.2秒間到着を待つ。再試行では観測済みのずれを保持し、待ち時間を計り直す。経路のバックアップはVRChatのCameraPathsにあるローカルファイルに限り、ファイルURLにも対応する。
- 退避時にDolly停止の応答があり、解決済みの退避目標と本体位置の差が50 cmを超えるか位置応答がないときは、直近の位置がすでに目標付近にある場合を除き、同じ地点を2点指定したワールド座標の経路で移動を補う。プレイヤーの100 m下のローカル経路を停止した状態で読み直し、飛行を解除する。通常は100 ms、応答の遅れや飛行継続時は最大250 msまでカメラを確保して表示を更新する。補助経路を再生した場合は停止を送る前の位置応答を退避の確認に使わない。定期撮影では退避先との位置差が50 cmを超えるか飛行オンの応答がある場合、該当する回に限り「自動化」の撮影結果に知らせる。画像の出力や類似判定は変更しない。
- 一時Dollyと定期撮影はカメラの予約を共有する。撮影と退避を終えてからカメラを解放し、画像保存・投稿中の次回利用を許す。Spoutを使う定期撮影との併用時はStreamingを維持する。経路の読み込みと本体位置・飛行状態のOSC応答は別に扱う。送信前の古い応答から退避成功を推定しない。
- `--capture-session` は標準入力の `warmup`、`capture`、`finish` で受信と書き出しを分ける。`--collage-in` は入力ごとにプロセスを維持し、受信時刻とRGBAを本体に返す。`--collage-out` は本体から渡された合成結果を同じPCの `ClipForVRChat Collage` で配信する。自身の出力を入力の候補から除外する。

### 通常画面

通常起動時は「写真」に処理結果と履歴を表示します。引数がなければクリップボードの読み取りは実行しません。画像はウィンドウへのドロップ、または「クリップボードから追加」で取り込みます。写真がないときは取り込み方法を案内します。

複数の入力画像は処理状況とともに表示し、処理が終わった写真を一覧に並べます。種類ごとの処理と投稿先は「自動化」から変更できます。自動保存と投稿範囲が広がる場合の確認は、ウィンドウ幅にかかわらず同じです。

### 使い方画面

「設定・使い方」から「使い方」を押すと、アプリの基本操作を説明する画面を表示します。

説明内容:

- 画像ファイルをドラッグ&ドロップして処理できること。
- 複数画像をまとめて処理できること。
- クリップボード画像を処理できること。
- 設定画面でローカル保存、Discord投稿、出力形式、出力先などを変更できること。
- Discord投稿にはWebhook URLが必要なこと。
- 「写真」で投稿済みの画像を選び、URLをコピーできること。

使い方画面にはDiscord公式のWebhook説明ページへのリンクを表示します。

```txt
https://support.discord.com/hc/ja/articles/228383668-%E3%82%A6%E3%82%A7%E3%83%96%E3%83%95%E3%83%83%E3%82%AF%E3%81%AE%E3%81%94%E7%B4%B9%E4%BB%8B
```

リンクをクリックすると、既定のブラウザで開きます。

### URLのコピー

「写真」で選択した写真の詳細に、利用可能な投稿URLとコピーボタンを表示します。複数選択ではコピーできる件数を表示します。QRコードから検出したURLは個別にクリックしてコピーできます。

### 設定画面

設定画面の詳細仕様は [`SETTINGS_SPEC.md`](SETTINGS_SPEC.md) で管理します。

この全体仕様では、設定画面が通常ユーザー向けの設定編集UIであり、`config.json` を直接編集しなくても機能ON/OFF、縮小処理、投稿処理、撮影処理、OSC、更新確認、自動起動を切り替えられることだけを規定します。カテゴリは設定画面の左側、狭いときは上部に表示します。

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

### 写真の一覧と詳細

写真をワールドごとにまとめ、分からない場合は日付ごとに表示します。Ctrl+Fで検索欄に移動し、ワールド名、同席者、日付やファイル名で検索できます。種類やピン留めでも絞り込みます。

- 一覧の幅に応じて写真の列数を変えます。写真を選ぶと、右側または下部にプレビューや投稿状態、保存先などを表示します。
- Ctrlクリックで個別に選択・解除、Shiftクリックで範囲選択、空いた場所からのドラッグで矩形選択ができます。7枚までの選択を「マルチカメラ」に渡して合成できます。
- 削除時はDiscordの投稿、PCに保存したファイル、一覧のどこから消すかを選びます。ピン留めされた写真は対象から除きます。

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

- 初回は設定画面を開きます。設定がある場合は起動時の入力を処理し、結果やエラーを表示します。
- ナビゲーションから各画面を開きます。「設定・使い方」には設定カテゴリ、使い方、情報へのリンクがあります。
- 画像のドロップは処理と結果表示、設定ファイルのドロップは設定画面を開く操作です。「マルチカメラ」の画像モードではドロップした画像を合成用の枠に割り当てます。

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
- 複数の投稿URLがある場合: 「写真」で対象を選んでURLをまとめてコピーできるようにする。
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
