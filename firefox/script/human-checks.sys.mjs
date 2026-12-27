import { hostOf } from "./settings-file.sys.mjs";

/** What the agent gets instead of the content of a CAPTCHA. */
export const HUMAN_CHECK =
  "This is a check for humans. Only the user can complete it. If the page needs it, ask them to, then go on.";

// Where the services say their frames come from: reCAPTCHA, hCaptcha and Cloudflare Turnstile.
const FRAMES = [
  /^(www\.google\.com|recaptcha\.google\.com|www\.recaptcha\.net)\/recaptcha\//,
  /^(.+\.)?hcaptcha\.com\//,
  /^challenges\.cloudflare\.com\//,
];

/** Whether a document is a known CAPTCHA in a page, or is inside one. */
export function isHumanCheck(windowGlobal) {
  for (let context = windowGlobal.browsingContext; context?.parent; context = context.parent) {
    const uri = context.currentWindowGlobal?.documentURI;
    if (/^https?$/.test(uri?.scheme) && FRAMES.some((frame) => frame.test(hostOf(uri) + uri.filePath))) {
      return true;
    }
  }
  return false;
}
