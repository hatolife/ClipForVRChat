// Wailsが公開するアプリ本体の呼び出し口。ブラウザ単体で開いた場合はundefinedになる。
export const api = window.go?.main?.App
