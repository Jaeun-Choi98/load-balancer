import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// 개발 서버(npm run dev)는 /api, /sse 를 Go 서버로 넘긴다. 주소는 LB_API 로 바꿀 수 있다.
const api = process.env.LB_API ?? 'http://127.0.0.1:8080'

export default defineConfig({
  plugins: [react()],
  build: {
    // Go 서버가 SpaHandlerRoot("build") 로 서빙한다
    outDir: '../cmd/server/build',
    emptyOutDir: true,
    // SpaHandlerRoot 가 .svg 요청을 막으므로 작은 에셋도 파일로 두지 않는다
    assetsInlineLimit: 0,
  },
  server: {
    port: 3000,
    // 도움말이 ../cmd/server/README.md 를 불러오므로 상위 폴더 접근을 허용한다
    fs: { allow: ['..'] },
    proxy: {
      '/api': api,
      '/sse': api,
    },
  },
})
