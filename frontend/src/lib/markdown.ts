import { marked } from "marked";
import DOMPurify from "isomorphic-dompurify";

marked.setOptions({ breaks: true, gfm: true });

// DOMPurify's defaults stop script. These go further, because the output is
// also shown on the public /share page, where the text was written by someone
// else (a wiki page, a backlog item): no form to type a passphrase into and
// send away, no styling that could cover the page with a fake prompt.
// `input` stays: a task list's checkbox is one, and without a form it sends
// nothing.
const SANITIZE = {
  FORBID_TAGS: ["form", "button", "textarea", "select", "style"],
  FORBID_ATTR: ["style", "form", "formaction"],
};

// renderMarkdown is the single sanitized markdown → HTML pipeline. marked.parse
// output is passed through DOMPurify before it ever reaches the DOM —
// mandatory because share content is rendered on the public, unauthenticated
// redeem page.
//
// shortcut: remote images still load, so opening a link can call a third-party
// host from the guest's browser (wiki pages rely on images served by the
// wiki). Restrict `img` sources here if that ever has to stop.
export function renderMarkdown(content: string): string {
  return DOMPurify.sanitize(marked.parse(content) as string, SANITIZE);
}
