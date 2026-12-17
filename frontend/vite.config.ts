import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// In development the API runs separately (wartracker serve, port 8080).
export default defineConfig({
  plugins: [react()],
  server: {
    proxy: { "/api": process.env.API_URL ?? "http://localhost:8080" },
  },
});
