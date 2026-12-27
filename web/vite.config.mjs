export default {
  server: { proxy: { "/api": "http://127.0.0.1:8088" } },
  build: {
    rollupOptions: { output: { manualChunks: { graph: ["@xyflow/react"] } } },
  },
};
