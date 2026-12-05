import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import { fileURLToPath, URL } from 'node:url'

// master 把前端挂在 /<console_path>/ 下（StaticFS），因此资源必须使用相对路径；
// 路由使用 hash 模式，避免在没有 SPA 回退的情况下刷新子路由 404。
export default defineConfig({
  base: './',
  plugins: [vue()],
  resolve: {
    alias: {
      '@': fileURLToPath(new URL('./src', import.meta.url))
    }
  },
  server: {
    port: 9528,
    proxy: {
      '/api/v1': {
        // master 的控制台默认以明文 HTTP 提供服务（加密需运维显式开启）。
        target: process.env.VITE_PROXY_TARGET || 'http://localhost:8080',
        changeOrigin: true,
        // 本机开发临时开启加密时用自签证书，公共 CA 校验必然失败，跳过校验；
        // 生产部署的前端由 master 同源提供，不经过这一层代理。
        secure: false
      },
      // MCP 接入面：控制台页展示的端点取自当前页面来源（开发模式即 9528），
      // 这里把 /mcp 一并代理到 master，开发环境下复制出去的地址也能直接连上。
      '/mcp': {
        target: process.env.VITE_PROXY_TARGET || 'http://localhost:8080',
        changeOrigin: true,
        secure: false
      }
    }
  },
  build: {
    outDir: 'dist',
    chunkSizeWarningLimit: 2000,
    rollupOptions: {
      output: {
        manualChunks: {
          vendor: ['vue', 'vue-router', 'vuex'],
          element: ['element-plus', '@element-plus/icons-vue'],
          charts: ['echarts']
        }
      }
    }
  }
})
