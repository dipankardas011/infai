import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

export default defineConfig({
  // The content security policy refuses data: fonts.
  build: { assetsInlineLimit: 0 },
  plugins: [react()],
});
