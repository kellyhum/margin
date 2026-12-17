import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";
import tailwindcss from "@tailwindcss/vite";

// https://vite.dev/config/
export default defineConfig({
    build: {
        rollupOptions: {
            input: {
                popup: "index.html",
                background: "src/background.ts",
            },
            output: {
                entryFileNames: (chunk) => {
                    if (chunk.name === "background") {
                        return "background.js";
                    }
                    return "assets/[name]-[hash].js";
                },
            },
        },
    },
    plugins: [react(), tailwindcss()],
    resolve: { dedupe: ["react", "react-dom"] },
});
