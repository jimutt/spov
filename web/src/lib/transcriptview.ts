import { SvelteSet } from "svelte/reactivity";
import { hasMarkup, render } from "./markdown";

/**
 * What a reader opened in a transcript, by the blocks' stable keys, and
 * the messages already rendered. Apart from the component that draws them,
 * which goes while the outline is open.
 *
 * @decision(DL-058) @decision(DL-070)
 */
export class TranscriptView {
  /** Runs of events shown in full. */
  readonly expanded = new SvelteSet<string>();
  /** Blocks whose who and when were asked for. */
  readonly revealed = new SvelteSet<string>();
  readonly #rendered = new Map<string, string | null>();

  toggleRun(key: string): void {
    if (!this.expanded.delete(key)) this.expanded.add(key);
  }

  toggleDetails(key: string): void {
    // A tap that ends a text selection is not a request for details.
    if (typeof window !== "undefined" && window.getSelection()?.toString()) return;
    if (!this.revealed.delete(key)) this.revealed.add(key);
  }

  /** The line under a block: who and when, on hover, focus or tap. */
  detailsClass(key: string): string {
    return `mt-1 text-xs text-faint tabular-nums transition-opacity duration-150 ${
      this.revealed.has(key) ? "opacity-100" : "opacity-0 group-hover:opacity-100 group-focus-within:opacity-100"
    }`;
  }

  /**
   * One message's text as HTML, or null when it has no markup and the
   * plain text will do. Remembered by the text: the template asks twice
   * for each message, and is drawn again on every arriving frame.
   *
   * @decision(DL-063)
   */
  markdown(text: string | undefined): string | null {
    if (!text) return null;
    const known = this.#rendered.get(text);
    if (known !== undefined) return known;
    const html = hasMarkup(text) ? render(text) : null;
    this.#rendered.set(text, html);
    return html;
  }
}
