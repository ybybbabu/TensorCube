import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import product from "../internal/branding/product.json";

export default defineConfig({
  base: "./",
  plugins: [
    react(),
    {
      name: "product-title",
      transformIndexHtml: (html) => html.replace("__PRODUCT_TITLE__", () =>
        product.name.replace(/\s+/g, "").replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;")),
    },
  ],
});
