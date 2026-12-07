const fs = require("node:fs");
const path = require("node:path");

const bundled = path.join(__dirname, "branding", "product.json");
const product = require(fs.existsSync(bundled) ? bundled : "../internal/branding/product.json");

module.exports = {
  ...product,
  env: (suffix) => `${product.id.toUpperCase()}_${suffix}`,
};
