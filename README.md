# ClipForVRChat

ClipForVRChat は、VRChat で外部画像URLを使いやすくするための Windows アプリです。

画像を VRChat で扱いやすい 2048x2048px 以内へ縮小し、必要に応じて Discord に投稿して、画像URLをクリップボードへコピーします。

## できること

- 画像を縦横 2048px 以内に縮小
- 複数画像をまとめて処理
- PNG または JPG で保存
- 縮小画像をPCに保存
- Discord Webhook に画像を投稿
- 投稿された画像URLをクリップボードへコピー
- 画像内のQRコードURLを検出してDiscord本文と写真の詳細に表示
- 処理した画像を、撮ったワールドや一緒にいた人と一緒に一覧へ保存
- 一覧からDiscord上の投稿画像を削除
- 画像の種類ごとに、縮小、保存、投稿、URLコピー、QR読み取りを切り替え
- 常に手前に表示する小さな窓
- VRChatで撮影された写真を自動で検知してDiscordへ投稿
- Win+Shift+Sで保存されたスクリーンショットを自動で検知してDiscordへ投稿
- VRChat User CameraをOSCで操作し、Stream Camera(Spout)方式で自動撮影
- 「マルチカメラ」で複数の構図や写真を2〜7枠に並べて1枚に合成
- VRChatから受信したOSCを他アプリ向けの別UDPポートへ転送

## 使い方

### 1. ダウンロード

最新リリースから `ClipForVRChat-vX.Y.Z-windows-amd64.zip` をダウンロードします。

https://github.com/hatolife/ClipForVRChat/releases/latest

zipを展開し、フォルダ内の `ClipForVRChat.exe` を起動してください。

同じリリースには、zip本体とは別に `ClipForVRChat-vX.Y.Z-windows-amd64.exe.asc` も添付されています。`.exe.asc` は通常利用者向けzip内の `ClipForVRChat.exe` をPGP署名検証するためのファイルです。通常はzipだけダウンロードすれば使用できます。

PGP署名を確認する場合は、zipを展開し、`ClipForVRChat.exe` と同じフォルダに `.exe.asc` を置いてください。公開鍵は `release-signing@hato.life` の鍵を使用し、取り込んだ鍵のfingerprintが `BE40 AA8D 082F 493F 613B C072 21DC 3486 1B40 E77D` と一致することを、このREADMEや公式配布ページなどRelease assetとは別の信頼経路で確認してください。同じReleaseに同梱されたURLや公開鍵だけでは、公開鍵自体の真正性は確認できません。信頼済みfingerprintの公開鍵で `gpg --verify ClipForVRChat-vX.Y.Z-windows-amd64.exe.asc ClipForVRChat.exe` が成功した場合に限り、exeと署名の組み合わせがその鍵で署名されたものだと判断できます。

### 2. 初回設定

初めて起動したときは設定画面が開きます。

まずはそのまま保存しても使用できます。Discordへ投稿したい場合は、Discord Webhook URL を設定してください。

設定は `ClipForVRChat.exe` と同じ場所の `config.json` に保存されます。通常はこのファイルを直接編集する必要はありません。

### 3. 画像を入れる

アプリ画面のどこにでも、画像ファイルをドラッグ&ドロップできます。複数まとめて入れることもできます。

クリップボードにコピーした画像は、ナビゲーションの「クリップボードから追加」で入れます。

処理中の画像は「写真」の一番上に進み具合が表示され、終わると一覧へ並びます。失敗した画像は理由と一緒に表示されます。

`ClipForVRChat.exe` にファイルやフォルダを直接ドラッグ&ドロップした場合、画像ファイルは入力画像として処理します。画像以外のファイルは `<元パス>.gpg`、フォルダは `<フォルダパス>.zip.gpg` としてGPG暗号化します。

### 4. URLをコピーする

Discordへ投稿した画像は、「写真」で選んで「URLをコピー」を押すとURLをコピーできます。複数選ぶとまとめてコピーします。

「自動化」の表で「URLを自動コピー」を付けた種類の画像は、1枚だけ処理したときに自動でコピーされます。

### 5. QRコードのURLを読み取る

「自動化」の表で「QRを読む」を付けた種類の画像から、QRコードのURLを読み取ります。

読み取ったURLはDiscord投稿の本文へ追記し、写真の詳細にも表示します。1枚に複数のQRコードがある場合も、読み取れたURLをまとめて表示します。URL以外の文字列が入ったQRコードは表示しません。

### 6. 写真を探す、整理する

「写真」には、処理した画像がワールドごとに並びます。**Ctrl+F** で検索欄に移動します。ワールド名、一緒にいた人、日付、ファイル名で検索でき、画像の種類とピン留めで絞り込めます。

- Ctrlキーを押しながらクリックすると複数選択、Shiftキーを押しながらクリックすると範囲選択できます。何もない場所からドラッグして囲むこともできます。
- 「削除」では、Discordの投稿、PCに保存したファイル、この一覧のどこから消すかを選べます。ピン留めした写真は削除されません。
- ワールドと一緒にいた人は、VRChatのログから分かった場合だけ記録します。分からない写真は日付ごとにまとめます。

Discord投稿、ローカル保存、QRコードURL取得のいずれも行われなかった画像は、一覧に残りません。

### 7. 画像の扱いを決める

「自動化」の表で、画像の種類ごとに縮小、保存、Discordへ投稿、URLを自動コピー、QRを読むを切り替えます。変更はすぐ保存されます。Discordへ投稿する画像が増える変更だけ、保存前に確認します。

- 手で入れた画像: ドロップした画像とクリップボードの画像です。
- VRChatで撮った写真: VRChatの写真フォルダを見張り、新しい写真を処理します。
- スクリーンショット: WindowsのScreenshotsフォルダを見張り、Win+Shift+Sなどで保存された画像を処理します。
- 自動撮影: このアプリが撮った画像です。必ずPCへ保存します。

投稿先のWebhook URLは種類ごとに分けられます。空の種類は「ふだんの投稿」のWebhook URLへ投稿します。

### 8. 接続を確認する

ナビゲーションの接続状態を押すと、VRChat、ClipForVRChat、他のOSCアプリのつながりと、いま必要な操作を確認できます。OSCのやりとりの記録、カメラの状態の初期化、不具合報告用データの作成もここから行えます。

### 9. 小さな窓で使う

ナビゲーションで「ミニウィンドウ」を押すと、常に手前に表示する小さな窓へ切り替わります。最新の写真のURLコピー、保存先を開く、削除、自動撮影の停止ができます。

### 10. VRChatを自動撮影する

「カメラ」では、VRChat User CameraをOSCで操作し、指定した構図を順番に撮影できます。

上から見た配置図でカメラをつまんで動かすか、右側の数値で位置と向きを決めます。撮れる絵の予想を見ながら調整し、「1枚ためし撮り」で確かめられます。

自動撮影は初期状態では無効です。使う場合は「自動撮影を始める」を押します。「間隔を変える」で撮影間隔、最初の待ち時間、開始時撮影を設定できます。開始時撮影は既定ONですが、AvatarBeacon basisが使える状態、またはフォールバックモードが使える状態になるまで待ってから実行します。

Stream方式はVRChat Stream CameraのSpout映像を内蔵の `spout-capture.exe` で直接受信して保存します。通常利用者向けzip内の `ClipForVRChat.exe` には、`spout-capture.exe` と実行に必要な `SpoutLibrary.dll` が埋め込まれており、初回使用時にClipForVRChatが管理フォルダへ展開して呼び出します。通常はユーザーが直接起動せず、ClipForVRChatが自動撮影時に呼び出します。Photo方式はVRChat標準写真を使うフォールバックで、VRChat側のシャッター音が発生します。

`spout-capture.exe` と `SpoutLibrary.dll` は、VRChat Stream Cameraの実体であるSpout senderから映像フレームを受け取るために必要です。Spout/DirectX/OpenGL/DLLロードなどのWindowsネイティブ処理を本体プロセスに混ぜると、GPUやDLLまわりの失敗がアプリ全体のクラッシュにつながりやすくなります。そのためv0.1.8では、Spout受信だけを小さい別プロセスへ分離し、本体exeにはそのhelper一式を埋め込みます。本体はOSC制御、設定、保存後処理、履歴、Discord投稿を担当します。

`spout-capture.exe` はSpoutの送信元を列挙し、静止画や連続したフレームを受信します。PNGと処理結果のJSONを出力するほか、「マルチカメラ」ではアプリ本体と映像を受け渡します。「Spout配信開始」を押すと、同じPCの別アプリが合成映像を受信できます。Discord Webhook URLや設定ファイルを読み取らず、画像や設定を外部へ送信するネットワーク通信も行いません。`SpoutLibrary.dll` はSpout2 SDKの実行時DLLで、`spout-capture.exe` がsender列挙とフレーム受信に使います。ヘルパーのソースは `tools/spout-capture/main.cpp`、ビルド設定は `tools/spout-capture/CMakeLists.txt` にあり、Spout2はBSD 2-Clause Licenseの `SpoutLibrary` を使用します。

配布物を確認するときは、公式Releaseまたは公式配布元から通常利用者向けzipを取得してください。通常利用者向けzipには `ClipForVRChat.exe`、`ClipForVRChat-vX.Y.Z-windows-amd64.exe.asc`、`Release-signing-public-key.url`、`README.md`、`LICENSE`、`AvatarBeacon_v0.0.1.unitypackage` が入ります。Release buildでは、同梱する `AvatarBeacon_v0.0.1.unitypackage` をAvatarBeacon Releaseの `.asc` 署名と `release-signing@hato.life` の固定fingerprintで検証します。PGP署名まで確認する場合は、zip内の `ClipForVRChat.exe` と `.exe.asc` を検証してください。

Release Assetsには、検証・切り分け用に `ClipForVRChat-vX.Y.Z-windows-amd64-separated.zip` も添付します。このzipには `ClipForVRChat.exe`、`spout-capture.exe`、`SpoutLibrary.dll`、`Spout2-LICENSE.txt`、`AvatarBeacon_v0.0.1.unitypackage` が入ります。helper単体確認や外部helper指定での切り分けが必要な場合だけ使用してください。`spout-capture.exe` だけ、または `SpoutLibrary.dll` だけではStream方式は動作しません。

Stream方式で `Spout helperが見つかりません`、`Spout helperは見つかりましたが実行確認に失敗しました` と表示される場合は、単一exe版を使っているか、分離版zipを使う場合は `spout-capture.exe` と `SpoutLibrary.dll` が両方残っているか確認してください。

自動撮影では、画像と同じ場所にsidecar JSONを保存できます。sidecar JSONには撮影時刻、構図、Stream sender情報、VRChat output logから取得できた同席ユーザー、world ID、instance ID、画像SHA256を記録します。PNG/JPEG画像内にも、設定に応じて自動撮影メタデータを埋め込めます。

プレイヤー基準構図は、AvatarBeacon導入済みアバターから受け取る `avatar_osc` basis を基本にします。標準OSCだけでは動かず、positionとyawはHead基準で、player root そのものではありません。専用ギミックなしの場合は `manual` basis で手動保存した基準位置をフォールバックとして使えます。確認手順は `docs/v0.1.8-avatar-osc-basis-verification.md` と `docs/v0.1.8-player-local-verification.md`、AvatarBeaconの詳細は `docs/avatarbeacon-spec.md` を参照してください。

AvatarBeaconが使えない環境では、フォールバックモードを使えます。フォールバックモードでは、VRChat内であらかじめ配置したローカルアンカーCameraを使うため、ClipForVRChatはCamera Poseを送信しません。AvatarBeacon未受信時の自動ON、受信復帰時の自動OFFも設定できますが、どちらも既定OFFです。

AvatarBeacon は `avatar_osc` basis 確認用の汎用アバターギミックで、ClipForVRChat専用ではありません。AvatarBeaconの元ファイルは別リポジトリで管理し、ClipForVRChatの通常zipと分離版zipには当面 `AvatarBeacon_v0.0.1.unitypackage` を同梱します。Unityへimportすると `Assets/PoppoWorks/AvatarBeacon/...` が追加される形を想定しています。

RC確認時の詳しい確認手順は、`docs/v0.1.8-stream-spout-verification.md`、`docs/v0.1.8-player-local-verification.md`、`docs/v0.1.8-embedded-metadata-verification.md` を参照してください。

#### マルチカメラで複数の構図や写真を1枚にまとめる

ナビゲーションで「マルチカメラ」を開きます。画面内のプレビューを見ながら2〜7枠に分け、境界線の位置や傾き、各枠の拡大率や中心を調整できます。

- **Spout** は複数の映像を組み合わせます。VRChatでOSCとSpoutを有効にし、Dollyを時間ベース、補間をLinear、イージングなし、複数視点ではストリーミングを「複数」にします。「映像確認」では画像の保存や投稿は行いません。5〜7視点の高速撮影では経路を2回に分けるため、前半と後半に時間差があります。
- **順次撮影（1台）** は1台のカメラで構図を順番に撮ります。同じ構図を複数枠に割り当てても撮影は1回です。構図ごとに撮影時刻がずれます。
- **画像** は手元の写真を使います。選択した枠から順に画像をドロップするか、「画像を選択」で追加し、「合成して出力」を押します。「写真」で合成したい画像を選び、「マルチカメラで合成」から開くこともできます。

別のタブに移ると、映像のプレビューと合成映像のSpout配信は止まります。「マルチカメラ」に戻ると、編集中の配置や構図から作業を続けられます。

**Dollyの準備や退避で、VRChatの現在の経路が置き換わります。** 残したい経路は先に保存してください。初回は「既存のDolly経路をバックアップ」がオンです。バックアップに失敗すると撮影を中止します。撮影時だけ起動する設定では、撮影後に経路と本体を退避し、飛行を解除します。応答が届かない項目は「未確認」と表示します。

#### マルチカメラで定期撮影する

1. 「マルチカメラ」で「Spout」か「順次撮影（1台）」を選び、各枠に構図を割り当てます。
2. 画面下の「間隔」に10〜86400秒の整数を入れます。5分おきなら300秒です。「初回待機」が0秒で「開始時にも撮影」がオンなら、準備ができ次第1枚目を撮ります。オフなら初回待機の後に撮影間隔の分だけ待ちます。
3. **「定期撮影を開始」** を押します。次回までの時間は画面下に、保存した写真は「写真」に表示されます。撮影できなかった場合は画面下に理由を表示し、次の撮影時刻に再試行します。
4. 途中で配置や間隔を変えたら「定期撮影に適用」を押します。停止中に押すと設定だけを保存します。止めるときは **「定期撮影を停止」** を押します。

「カメラ」とタイマーを共有しています。他のタブや小さな窓に移っても撮影は続きます。有効なままアプリを終了した場合は、次の起動時に保存した設定で再開します。「カメラ」の「定期撮影の合成を編集」で適用中の配置を開けます。「合成を解除」を押すと通常の構図に戻り、動作中のタイマーはそのまま続きます。

- **固定Dolly** は「撮影時だけDollyを起動」をオンにします。毎回、撮影前に経路を入れ替え、終了後に退避します。バックアップをオンにしていると撮影のたびに経路を書き出します。オフにすると既存の経路を保存せずに置き換えます。
- **送信元を指定する場合** は「撮影時だけDollyを起動」をオフにし、各枠に配信中のSpout送信元を指定します。保存した送信元が「一覧外」と表示された場合も、「映像確認」で指定した名前から受信を試せます。送信元を指定した定期撮影では経路を操作しません。1つでも受信できない回は合成画像を保存・投稿しません。
- **順次撮影（1台）** でStream方式を使う場合、「設定・使い方」の「撮影処理」から「撮影と出力」を開くと、Spoutの送信元を指定できます。自動選択をオフにして名前を指定すると、一覧にない送信元も、その名前で受信できるか確認します。
- **保存とDiscord投稿** は「自動撮影」の設定に従います。Spoutの定期撮影は合成画像だけを保存します。順次撮影は個々の写真もPCに残り、「合成画像のみ投稿」をオンにするとDiscordには合成画像だけを送ります。「画像」とSpoutの単発出力には「手で入れた画像」の設定を使います。

### 11. コマンドラインで確認する

PowerShell、cmd、Git Bash からバージョンとヘルプを確認できます。

```pwsh
.\ClipForVRChat.exe --version
.\ClipForVRChat.exe --help
```

`ClipForVRChat.exe` は通常のGUIアプリとしてビルドしているため、コマンドライン出力が次のプロンプト表示後に出る場合があります。これは通常起動時に余計なコンソールを表示しないための仕様です。

## Discord設定

Discord投稿を使うには、投稿先チャンネルの Webhook URL が必要です。

### Webhook URL の作り方

1. Discordで投稿先にしたいサーバーとチャンネルを開きます。
2. チャンネルの設定を開きます。
3. 「連携サービス」または「インテグレーション」から Webhook を作成します。
4. 作成した Webhook のURLをコピーします。
5. ClipForVRChat の「自動化」を開き、「Discordの投稿先」の「ふだんの投稿」に貼り付けます。
6. 表で、投稿したい種類の「Discordへ投稿」を付けます。

Discord公式の説明:

https://support.discord.com/hc/ja/articles/228383668-%E3%82%A6%E3%82%A7%E3%83%96%E3%83%95%E3%83%83%E3%82%AF%E3%81%AE%E3%81%94%E7%B4%B9%E4%BB%8B

Webhook URL は、投稿できる権限を持つURLです。知らない人に共有しないでください。

Discord投稿では、本文に含まれる `@everyone`、`@here`、ユーザー/ロールメンションが通知を発生させないよう、メンションを無効化して送信します。

## 設定

画像の扱いは「自動化」、構図と撮影間隔は「カメラ」で決めます。細かい設定は、ナビゲーションの「設定・使い方」から開きます。設定画面の変更は「保存」を押すと反映されます。

### 撮影処理

- AvatarBeacon受信状態: `avatar_osc` basisの状態、最終受信、position、yaw、エラーを確認できます。
- フォールバックモード: AvatarBeaconなしで、VRChat内に配置済みのローカルアンカーCameraを使います。
- 撮影と出力: Stream/Photo方式、Spout helper、sender、自動選択、各操作の待機時間、録画デバッグ、保存先、保存形式、ファイル名、sidecar JSON、画像埋め込みメタデータを設定できます。
- Camera状態復元: 撮影後にUser CameraのMode、Pose、Streaming、Zoom、Exposure、表示対象mask類などをできるだけ戻します。
- 撮影終了時: Camera LockとFlyingをOFFにします。待機カメラ位置への移動は任意で、既定OFFです。

### OSC

- OSCホスト: 通常は `127.0.0.1` です。
- OSC送信ポート: ClipForVRChatからVRChatへ送るUDPポートです。初期値は `9000` です。
- OSC受信ポート: VRChatから外部アプリへ届くUDPポートです。初期値は `9001` です。
- カメラOSCリセット: VRChat User CameraのOSC操作状態を戻したいときに使います。
- プレイヤー基準の取得元: 通常は `avatar_osc`、専用ギミックなしの場合は `manual` を使います。
- OSC転送: VRChatから受信したOSC packetを、他アプリ用の別ポートへ転送できます。
- OSC受信ログ/送信ログ: 接続画面で確認し、絞り込みやコピーができます。診断用には `logs/osc_recieve.jsonl` と `logs/osc_send.jsonl` に保存されます。
- OSCデバッグ送信: 接続画面から、現在のVRChat OSC送信先へ任意のOSCを送れます。

### その他

- PC起動時に自動起動: Windows Startupフォルダに現在のexeへのショートカットを作成または削除します。
- 更新確認: 起動時にGitHub Releasesを確認し、新しいバージョンがあるか調べます。初期値はONです。
- 更新通知: 新しいバージョンが見つかったとき、画面上部に通知を表示します。初期値はONです。

自動撮影の `player_local` は AvatarBeacon の `avatar_osc` basis を既定にし、専用アバターギミックがない場合だけ `manual` basis またはフォールバックモードに切り替えて使います。受信状態や最終受信時刻、position/yaw は接続画面と設定画面の撮影処理カテゴリで確認できます。

## 画面

左のサイドバーで画面を切り替えます。アプリ名の横のボタンでアイコンだけに折りたたむと、写真やプレビューを広く表示できます。折りたたみ状態は次回も引き継ぎます。ウィンドウの幅が狭いときは、画面上部にタブが並びます。

| 画面 | できること |
| --- | --- |
| 写真 | 写真を検索して選び、詳細や保存先を確認します。複数の写真を選んでまとめてURLをコピーしたり、合成したりできます。 |
| カメラ | 配置図で構図を動かし、予想図や数値を確認します。画面下で撮影間隔を変えたり、自動撮影を開始・停止したりできます。 |
| マルチカメラ | 2〜7枠の配置と構図をプレビューで調整します。画面下で定期撮影を設定できます。 |
| 自動化 | 画像の種類ごとに処理を選び、縮小、フォルダ、投稿先を設定します。 |
| 接続 | 接続状態を押すと、VRChatや他のOSCアプリとの接続と、送受信の記録を確認できます。 |
| 設定・使い方 | 撮影やOSCの詳細設定、使い方、バージョン情報を開きます。 |

設定画面に未保存の変更がある場合は、変更された項目が表示されます。設定画面から離れる前に、保存、破棄、キャンセルを選べます。

新しいバージョンが見つかった場合は画面上部に通知を表示します。通知内のボタンからGitHub ReleasesまたはBOOTHを開けます。通知右端の×ボタンで、その起動中は通知を閉じられます。

### 使い方画面

アプリ内で基本的な使い方を確認できます。

Discord Webhook の作り方を確認するための公式リンクもあります。

### 情報画面

アプリのバージョン、ライセンス、GitHub、バグ報告先を確認できます。

不具合報告用データを作成できます。作成時には確認用zipと、添付用の暗号化済み `.zip.gpg` が作成されます。

バグ報告:

https://github.com/hatolife/ClipForVRChat/issues

## 保存されるファイル

- `config.json`: アプリ設定
- `history.json`: 写真の一覧。画像URL、保存先に加え、VRChatのログから分かったワールド名と一緒にいた人の名前を含みます。不具合報告用データには人の名前を含めません
- `output` フォルダ: ローカル保存した縮小画像
- `logs/YYYY-MM-DD.log`: 診断ログ
- `logs/osc_send.jsonl`: ClipForVRChatから送信したOSCログ
- `logs/osc_recieve.jsonl`: VRChatから受信したOSCとforwardのログ
- `diagnostics/`: 不具合報告用データの確認用zipと暗号化済み `.zip.gpg`
- `%LOCALAPPDATA%` 配下の単一起動管理フォルダ: 未保存設定の下書きと、単一exe版から展開したSpout helperの一時キャッシュ
