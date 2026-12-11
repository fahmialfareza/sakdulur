// Product name and public origin, used by metadata, structured data, llms.txt and legal text.
// The domain comes from NEXT_PUBLIC_APP_URL (https://sakdulur.com in production).
export const BRAND = "Sakdulur";
export const SITE_URL = (process.env.NEXT_PUBLIC_APP_URL || "http://localhost:3000").replace(/\/+$/, "");

// Feature suggestions go to the maintainer on WhatsApp (international format, digits only).
export const SUGGESTIONS_WHATSAPP = "6285117319725";

// "Support Sakdulur": donations to the maintainer (Saweria for Indonesia, PayPal for everyone else).
export const SUPPORT_SAWERIA_URL = "https://saweria.co/fahmialfareza97";
export const SUPPORT_PAYPAL_URL = "https://paypal.me/fahmialfareza";
