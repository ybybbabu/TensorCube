import product from "../../../internal/branding/product.json";

export const PRODUCT_ID = product.id;
export const PRODUCT_NAME = product.name;
export const PRODUCT_NAME_COMPACT = product.name.replace(/\s+/g, "");
export const PRODUCT_NAME_ZH = product.localizedName;
