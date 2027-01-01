# 専用アバターギミックOSCでHead/avatar基準Poseを自動取得する

## 指示

> アバタービーコンが受信できない場合は最後に受信した座標を使うようにお願いしていたと思う。アプリを再起動しても同じワールドにいる場合は最後に受信した座標を使って撮影できるようにしてほしい。

> アバターピコンが受信できなくなった場合、最も新しい過去の最後の受信の座標値を使用するようにしてほしい

## 文脈

[接続画面の誤表示](../unreleased/329-implement-adopted-ui-redesign.md)の調査中に、マルチカメラで映像確認できても、AvatarBeaconの受信が途切れると開始時撮影が見送られる事例が報告された。

## 解釈

- 最新の正常な座標と向きを保持し、受信が途切れた間はその組を使用する。新しい正常値が届くと自動で切り替える。
- 新しい受信と最後の値の使用を区別する。初回未受信や、移動前の別ワールドの値の扱いにも注意する。

## 問題

旧仕様では受信した位置情報が古くなるたび、直近まで正常に受信できていても撮影できなくなる。

VRChatのログ監視時に座標の各軸を受信するたびにログを全文解析していた。約0.9 MBのテストログでは基準位置1回の確認で約1.97 MBを割り当てた。変更のないログの再解析を減らし、移動検出時には座標を引き継がないことを確認する。

`player_local` は現在、手動保存した基準Poseを使うため、プレイヤー移動や回転に自動追従できない。
標準VRChat OSCだけではローカルプレイヤーroot位置/Yawを直接取得できないが、YL-ATGの調査により、Avatar Dynamics Contact/Constraintを使った専用アバターギミックからworld座標相当をOSC Avatar Parametersとして外部へ送れる可能性がある。

## 期待する挙動

専用アバターギミックを導入したユーザーは、ClipForVRChatがVRChatから送られるOSC Avatar Parametersを受信し、Headまたは任意avatar transform由来のworld position/forwardを `player_local` のbasisとして自動更新できる。
通常の標準OSC利用者には影響せず、専用ギミック未導入時は従来の手動基準Poseまたはworld構図へ安全にフォールバックできる。

最後に正常に受信した位置を、受信の中断中も自動撮影やマルチカメラで使用できる。

## 受け入れ条件

- [x] 正常な位置を受信後、途切れたときは最後の正常値を使い、不完全な更新で上書きしない。
- [x] 復帰後は最新の位置を使う。接続や設定の表示では最後の値を使用していることが分かる。
- [x] 未受信、ワールド移動、手動基準、開始時と定期撮影、マルチカメラに対する動作を確認する。

- [x] 自動撮影設定に、player basis sourceとして `manual` / `avatar_osc` を選べる設定を追加する。
- [x] `avatar_osc` 有効時、VRChat OSC送信ポートから `/avatar/parameters/...` のbasis用parameterを受信できる。
- [x] 受信したpositionとforward/yawを、既存の `AutoCapture.PlayerLocal.BasisPose` 相当へ変換できる。
- [x] basis値の鮮度を判定する。旧仕様では古い値での撮影を止めていたが、上記の追加指示により受信途絶時の扱いを変更する。
- [x] 専用アバターギミック未導入、OSC無効、parameter不足、値欠落、鮮度切れ、異常値を区別して診断できる。
- [x] `player_local` 構図は `avatar_osc` basisが新鮮な場合にプレイヤー移動/回転へ追従して撮影できる。
- [x] 受信basisとresolved world poseをsidecar/埋め込みmetadataへ区別して記録できる。
- [x] 専用ギミックが必要な機能であること、通常の標準OSCだけでは動かないことをREADME/SPEC/UIへ明記する。
- [x] Windows実機で、専用アバター導入済みのVRChatからposition/yawを受け、正面/背後/斜め構図の追従撮影を確認する。

## ログ変更検出の追加確認

- [統合直後のWindows CI](https://github.com/hatolife/ClipForVRChat/actions/runs/53046777233) で、アバター変更直後に旧アバターの軸が混ざるケースが発生した。同じサイズのファイルを短時間に更新すると、更新時刻も同じになる場合がある。同じ更新時刻・同じ長さでログを入れ替え、古い位置と新しい軸を混ぜないことを確認する。

更新時刻を固定して同じ長さのログへ書き換えると、変更前は前のアバターの値と新しい軸を混ぜたり、インスタンスの変更を見落としたりした。パス・サイズ・時刻に加え末尾4 KiBの内容を照合するように修正した。ログ本文は保持しない。切り替えのテストを200回実行し、同じアバターの軸がそろうまで直前の完全な値を保つこと、別インスタンスでは破棄することを確認した。

## 受信が途切れたときの確認

- 受信時刻と有効な位置・向きを一緒に保持する。関係のないパラメーター、欠損、異常値で置き換えない。受信が再開したら新しい値に切り替える。保持中は `last_known` を返し、新たな動きとして追尾しない。
- Goテストで15分間の途絶、1時間前の値、無関係なパラメーターによる上書き防止、開始時の待機、各構図の位置更新、カメラ移動、手動設定、初回未受信を確認した。ログの書き換え・追記・切替と別ワールド・インスタンスへの移動を各100回検証した。
- Windowsのテスト用OSCで配信と他の信号を維持し、座標だけを停止した。「前回の位置を使用」の表示と、受信再開時の座標・表示の更新を確認した。VRChat上で利用者が移動したときの実際の写り方は引き続き確認する。
- 約0.9 MBのテストログで、位置確認1回の割り当て量は全文解析時の約1.97 MBから、末尾を照合する方式で約17 KBになった。複数のログからは更新時刻の最も新しいものを選ぶ。

- Windows実機で、最後にそろった位置と向きから約5分、10分、15分、20分経過した回も、最初の位置待ちに戻らず定期撮影が始まった。静止時にOSCQueryが示す位置とのずれは1 mm未満で、再受信時には受信中へ戻った。位置の取得と、VRChatがカメラへの移動指示に従うかどうかは別に検証する。

## 再起動時に静止している場合の追加調査

- 指定先の実行ファイルを入れ替え、同じVRChatに接続したまま再起動すると、別のパラメーターだけが届き、位置が未受信のまま開始時の撮影を待ち続けた。VRChatのローカルOSCQueryでは座標と向きを読み取れた。
- 起動時に位置がそろわない場合、接続中のVRChatが公開しているAvatarBeaconの現在値を取得できるようにする。完全かつ有効な値だけを使い、直近に受信した座標を優先する。別セッションや別アバターの位置を設定ファイルへ保存して引き継がない。
- VRChatが起動していない場合、接続先がローカルでない場合、取得できない場合、取得中に接続が変わった場合も検証する。
- 初回の有効な座標を得るまで、受信開始直後に限りローカルの [OSCQuery](https://docs.vrchat.com/docs/oscquery) から一括取得する。実機の起動時に1成分も届かなかった回は30秒で開始を見送り、次の定期撮影でも一部が未受信だった。同じ接続で取得処理を単独実行すると37〜40 msで6成分を取得した。
- ローカルのUDP受信とHTTP応答を組み合わせた確認で、無関係な信号だけでも位置を復元し、受信再開で更新されることを確認した。欠損値、不正な向き、取得先の不一致、リダイレクト、取得中の受信・アバター・インスタンス・受信処理の切り替えを含むテストを20回実施した。

- 修正前の実機では「もう一度確認する」を押しても位置を再取得できず、接続画面と撮影の失敗欄に英語の内部エラーが出ていた。初回の位置がない場合に限り、明示された再確認時にも現在値を照会し、未受信時には日本語で次の操作を案内する。

## 実装に必要な情報

### 参照調査

- [#139](139-investigate-player-basis-source.md)
- [#172](172-clarify-or-redesign-player-local-basis-behavior.md)
- YL-ATG: https://github.com/YozoraKurage/YL-ATG

### 対象スコープ

`avatar_osc` basis と AvatarBeacon は、`player_local` 構図をプレイヤー移動/回転へ追従させるために v0.1.8 で必要な機能として扱う。
標準OSC単体ではローカルプレイヤー位置/Yawを直接取得できないため、v0.1.8では手動 `manual` basis と専用アバターギミックによる `avatar_osc` basis の両方を正式な確認対象にする。

### 用語

- `manual basis`: 現在の「現在Poseをプレイヤー基準に保存」で保持する手動基準Pose。
- `avatar OSC basis`: 専用アバターギミックからOSC Avatar Parametersとして受けるHead/avatar transform基準Pose。
- `head basis`: Head付近を原点にするbasis。player rootそのものではないが、顔や視点中心の撮影構図に合わせやすい。
- `avatar basis`: Head以外の任意avatar transformを原点にするbasis。

### OSC受信parameter案

YL-ATG互換を優先する場合:

- position magnitude: `/avatar/parameters/ATG/p/x`
- position sign: `/avatar/parameters/ATG/p/x+`
- position magnitude: `/avatar/parameters/ATG/p/y`
- position sign: `/avatar/parameters/ATG/p/y+`
- position magnitude: `/avatar/parameters/ATG/p/z`
- position sign: `/avatar/parameters/ATG/p/z+`
- rotation vector magnitude: `/avatar/parameters/ATG/r/x`
- rotation vector sign: `/avatar/parameters/ATG/r/x+`
- rotation vector magnitude: `/avatar/parameters/ATG/r/y`
- rotation vector sign: `/avatar/parameters/ATG/r/y+`
- rotation vector magnitude: `/avatar/parameters/ATG/r/z`
- rotation vector sign: `/avatar/parameters/ATG/r/z+`

AvatarBeacon既定値は、ClipForVRChat名を含まない汎用parameterにする。
VRChat公式が定義していない任意Avatar Parameter名であり、`/avatar/parameters/` 配下に出るOSC addressは次の通り。

- `/avatar/parameters/coord/x`
- `/avatar/parameters/coord/xSign`
- `/avatar/parameters/coord/y`
- `/avatar/parameters/coord/ySign`
- `/avatar/parameters/coord/z`
- `/avatar/parameters/coord/zSign`
- `/avatar/parameters/forward/x`
- `/avatar/parameters/forward/xSign`
- `/avatar/parameters/forward/y`
- `/avatar/parameters/forward/ySign`
- `/avatar/parameters/forward/z`
- `/avatar/parameters/forward/zSign`

`ATG/*` 互換は既存YL-ATGとの検証・切り分け用に受信側へ残す。
過去RCで使った `CFVRC/basis/*` はClipForVRChat由来で汎用性が低いため、AvatarBeaconの既定parameterとしては使わない。

### 復元ロジック案

YL-ATG互換値は、Float parameterの0..1値と符号flagを組み合わせて座標を復元する。
調査時点のYL-ATGでは、受信値から約1000倍した絶対値を作り、`*+` parameterで正負を決めていた。
ClipForVRChat側では、この変換を設定可能にしておく。

- `scale`: 既定 `1000`
- `invertMagnitude`: 既定 `true`
- `positiveFlagThreshold`: 既定 `0`
- `maxAbsPosition`: 異常値除外用
- `freshnessSec`: 既定 `1` から `3`

forward/yawは、受信したforward vector相当の水平成分から算出する。

- `yaw = atan2(forward.x, forward.z)` を基本候補にする。
- 座標軸と符号は実機で確認し、設定または実装修正できるようにする。
- pitch/rollは当初使わず、`player_local` 変換にはYawだけを使う。

### Go側実装箇所候補

#### 今回の担当範囲

- `src/internal/appcore/config.go` と `src/internal/appcore/player_local.go` で、basis source / avatar OSC basis 復元 / 判定ロジックを先に実装する。

- `src/internal/appcore/config.go`
  - `AutoCapturePlayerLocalConfig` にbasis sourceとavatar OSC設定を追加する。
  - 既存configの後方互換Normalizeを追加する。
- `src/internal/appcore/player_local.go`
  - `AvatarOSCBasis` から `CameraPoseConfig` へ変換する関数を追加する。
  - Yaw算出、異常値除外、鮮度判定をテスト可能に分離する。
- `src/app.go`
  - 既存のOSC pose receiverと同じ受信ループで、avatar basis parameterも管理する。
  - 受信状態を設定画面へ返すAPIを追加する。
  - `ResolveCameraViewPose` に渡すbasisを、source設定に応じてmanual/avatar OSCから選ぶ。
- `src/frontend/src/main.js`
  - basis source選択、受信状態、最終受信時刻、position/yaw、診断エラーを表示する。
  - 専用アバターギミックが必要なことを短く明示する。

### テスト方針

- 受信OSC addressからaxis/signへ正しくマップできる。
- `scale`、`invertMagnitude`、sign flagの組み合わせでpositionを復元できる。
- forward vectorからYawを算出できる。
- stale/partial/invalid basisでは撮影に使わない。
- manual basis設定は既存挙動を壊さない。
- `avatar_osc` sourceが無効な環境でも通常起動・通常撮影に影響しない。

### 専用アバターギミック側の必要条件

- Modular Avatarで導入できるprefabにする。
- 既定の追跡対象はHead相当とし、必要に応じて対象Bone/Transformを変更可能にする。
- Avatar Dynamics Contact/Constraintでpositionとforward vectorをFloat parametersへエンコードする。
- Parameterは `coord/*` と `forward/*` を既定にし、ClipForVRChat固有名を含めない。
- YL-ATG互換 `ATG/*` はアプリ側の検証用受信経路として残す。
- Expression Parameter枠、Contact数、Performance Rankへの影響をREADMEへ書く。
- 既存アバターギミックとのparameter/tag衝突を避ける命名にする。

### UI/ドキュメントで明記する制限

- 標準OSCだけでは使えない。
- 専用アバターギミックを導入したアバター使用中だけ有効。
- デフォルトはHead基準であり、player root基準そのものではない。
- アバター切り替え、OSC無効化、parameter出力停止、値の鮮度切れで自動追従は停止する。
- 座標精度、遅延、更新頻度はVRChat/Avatar Dynamics/OSCの挙動に依存する。

### 静止時の起動と受信中断の実機確認

- 同じワールドに留まった状態で、再起動前には1軸がそろわず撮影を見送っていた。更新後は起動直後に同じPCのVRChatからOSCQueryで6軸を取得した。頭の位置の差は1 mm未満、約4秒で開始時撮影が始まった。5分後と10分後にも保持した位置と向きを使い、5構図の撮影・保存・投稿を確認した。設定ファイルの内容に変更はなかった。
- 頭の位置とユーザーカメラ本体の位置は別に確認する。静止時の5構図で後者が動かなかった例と画面の案内は [329](../unreleased/329-implement-adopted-ui-redesign.md) に記載した。移動・回転の検証結果は末尾に記録した。

### 実機確認項目

- 専用アバター導入後、ClipForVRChatにposition/yawが表示される。
- プレイヤーが前後左右へ移動するとpositionが追従する。
- プレイヤーがYaw回転するとbasis yawが追従する。
- `player_local` 正面/背後/斜め構図が、移動後も概ね同じ相対構図で撮影される。
- アバターを未導入アバターへ切り替えると、鮮度切れで安全に失敗する。
- OSCを無効にすると、診断表示が分かる。
- Stream/Spout方式とPhoto方式の両方でbasis解決が同じになる。

### 作業メモ

- 2026-07-02: Go runtime/app 層で avatar OSC basis 受信と snapshot API、player_local 撮影時の basis 解決までを先行実装する。frontend UI と appcore の復元ロジックは別作業者と分担する。
- 2026-07-02: frontend の自動撮影タブに `manual` / `avatar_osc` の basis source 表示と、`GetAvatarOSCBasisStatus` 想定の受信状態UIを追加する。
- 2026-07-02: README / SPEC / docs に、専用アバターギミック必須、標準OSC単独では動かない、Hips基準で player root そのものではないことを明記する。
- 2026-07-07: AvatarBeaconの既定位置基準をHeadへ変更する方針に合わせ、仕様文言をHead/avatar基準へ更新する。
- 2026-07-02: 実機確認では、AvatarBeacon既定の `coord/*` / `forward/*` を主経路にし、必要に応じてYL-ATG互換 `ATG/*` を切り分け用に使う。
- 2026-07-02: 監督レビューで、`/avatar/parameters/` 付きOSC addressをcanonical化する修正、Wails JS wrapper追加、構図保存時の `avatar_osc` basis適用、未使用の旧復元経路削除、sidecar/埋め込みmetadataへの basis source/pose 記録を追加した。

## 非対象

- VRChat client改造、メモリ読み、非公式APIによる位置取得。
- 任意ワールドのUdonなしでplayer rootを完全自動取得すること。
- Quest単体で外部Windowsアプリなしに完結すること。

## 2027年1月1日 定期撮影の実機検証時のテスト環境

VRChat起動中のWindowsで、OSCQueryの起動テストが模擬サーバーの値ではなく現在の座標を検出した。ログの更新時刻によって実機の標準フォルダーが先に選ばれる場合がある。テスト中のユーザープロファイルとローカルデータの参照先を一時フォルダーに限定する。実アプリのログ検索と前回位置の扱いは維持する。

## 2027年1月1日 移動後の追従

- WindowsのVRChatでAvatarBeaconの位置と向きを受け、移動を含む2回の定期撮影を確認した。検証中に最初の受信位置から水平距離で最大1.28 m、向きは最大179.4度変化した。各回5構図を撮り、追尾の向きは撮影時点の位置を基に解決した。実画像でも正面、背後、斜めの違いを確認した。
- カメラ本体の到達確認は別に行う。移動が続いて指定位置や向きが安定しない場合の見送り、再撮影時の経路の確認、測定結果は [329](../unreleased/329-implement-adopted-ui-redesign.md) を参照。

## アプリ再起動後の位置の復元

最後に正常に受信した基準はアプリのメモリーにしかなく、同じワールドで再起動しても、現在のアバターに送信機能がないと撮影を再開できなかった。

- 確認できたワールドと、最後に正常に受信した座標・向き・受信時刻を組にして、設定ファイルとは別に保持する。
- 再起動時に同じワールドにいると確認できた場合は、受信がない間もその位置を撮影に使う。現在の正常な受信を優先し、以前の値は新しい受信として扱わない。
- 別ワールド、ワールド不明、不完全な値、破損した記録、受信の再開を検証する。保存先に書き込めない場合も受信と撮影を妨げない。

### 実装と確認結果

- VRChatのログ監視でワールドを確認でき、AvatarBeaconを基準に選んだ場合、アプリが最後に検証した位置、向き、受信時刻の1件を `avatar-beacon-last.json` に保持する。受信中は3秒ごとに変更分を保存し、終了時にも反映する。設定ファイルは更新しない。ワールドと座標を復元する設定は照合用のハッシュで確認し、アバターIDやインスタンスの招待情報は書き込まない。
- 起動後のワールドが一致するまで待ち、別ワールド、判明しているインスタンスの不一致、座標の換算設定の変更、未来の時刻、破損した記録は除外する。画面や撮影から参照しても、保存時刻は変わらない。新しいOSCと起動時のOSCQueryは引き続き優先する。
- Windows実機で、1つ目のプロセスがVRChatから6軸を取得して終了した後、別のプロセスで受信とAvatarBeaconの再問い合わせを行わず、同じログを参照した。受信件数0のまま `last_known` で定期撮影の準備を通過し、前の位置・向きから3視点の固定Dollyを生成して映像を取得できた。テストでは受信の再開、読み書きの失敗、手動基準と移動検知への影響も確認した。
