const { build } = require("./package.json");
const product = require("./branding.cjs");

module.exports = {
  ...build,
  appId: `com.${product.id}.desktop`,
  productName: product.name,
  files: [
    ...build.files,
    { from: "../internal/branding", to: "branding", filter: ["product.json"] },
  ],
  linux: { ...build.linux, executableName: product.id },
};
