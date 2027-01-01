import { defineConfig } from 'vite'

// Vue本体は独立した静的ファイルとして同じ実行ファイルに埋め込む。
// カメラ画面への切替時には追加の読み込みを発生させない。
export default defineConfig({
  build: {
    rollupOptions: {
      output: { manualChunks: { vue: ['vue/dist/vue.esm-bundler.js'] } }
    }
  }
})
