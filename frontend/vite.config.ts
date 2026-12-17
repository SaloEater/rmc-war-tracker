import { defineConfig, loadEnv } from "vite";
import react from "@vitejs/plugin-react";

// In development the API runs separately (wartracker serve). Its address
// comes from API_URL, set in the shell or in the .env file at the repository
// root, the same file the backend reads.
export default defineConfig(({ mode }) => {
  const fileEnv = loadEnv(mode, "..", "API_");
  const api = process.env.API_URL ?? fileEnv.API_URL ?? "http://localhost:8080";
  return {
    plugins: [react()],
    server: { proxy: { "/api": api } },
  };
});
