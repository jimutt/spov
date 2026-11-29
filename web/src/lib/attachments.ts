/**
 * Images a message carries: the limits the server holds (mirrored, and
 * checked by TestTheAttachmentLimitsMatchTheBrowser), typing by the
 * first bytes, admitting files into a draft, and what the page keeps of
 * the images it sent. Pure functions, so vitest reaches them; the
 * composer and the transcript only draw them.
 *
 * @decision(DL-204) @decision(DL-206) @decision(DL-207)
 */

export const MaxMessageImages = 4;
export const MaxMessageImageBytes = 10 * 1024 * 1024;
export const MaxMessageImagesBytes = 20 * 1024 * 1024;

/** The picker's accept list: the four types the server takes. */
export const ImageAccept = "image/png,image/jpeg,image/gif,image/webp";

/** One image attached to a draft. */
export interface DraftImage {
  /** A key for the chip row, unique within the draft. */
  key: string;
  name: string;
  /** The image's type, read from its first bytes. */
  mime: string;
  size: number;
  /** The bytes as standard base64, which the server takes. */
  data: string;
  /** A data: URL of the same bytes, which the CSP admits. */
  url: string;
}

/**
 * imageType is the type a file's first bytes show, or "" when they are
 * not PNG, JPEG, GIF or WebP; the server reads them the same way.
 */
export function imageType(b: Uint8Array): string {
  const starts = (...p: number[]) => p.every((v, i) => b[i] === v);
  if (starts(0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a)) return "image/png";
  if (starts(0xff, 0xd8, 0xff)) return "image/jpeg";
  if (starts(0x47, 0x49, 0x46, 0x38, 0x37, 0x61) || starts(0x47, 0x49, 0x46, 0x38, 0x39, 0x61)) return "image/gif";
  if (b.length >= 12 && starts(0x52, 0x49, 0x46, 0x46) && b[8] === 0x57 && b[9] === 0x45 && b[10] === 0x42 && b[11] === 0x50) {
    return "image/webp";
  }
  return "";
}

/** base64 is standard base64 of bytes, built in chunks so a large file
 *  never spreads into one call's arguments. */
export function base64(b: Uint8Array): string {
  let s = "";
  for (let i = 0; i < b.length; i += 0x8000) {
    s += String.fromCharCode(...b.subarray(i, i + 0x8000));
  }
  return btoa(s);
}

/** A file offered to the draft: its name and its bytes. */
export interface Offered {
  name: string;
  bytes: Uint8Array;
}

/**
 * admit takes offered files into a draft as far as the limits allow, in
 * order, and says in one line which were not attached and why. The
 * server decides again.
 */
export function admit(draft: readonly DraftImage[], offered: readonly Offered[], key: () => string): { images: DraftImage[]; note: string } {
  const images = [...draft];
  let total = images.reduce((n, img) => n + img.size, 0);
  const refused: string[] = [];
  for (const f of offered) {
    const name = f.name || "image";
    const mime = imageType(f.bytes);
    if (!mime) {
      refused.push(`${name} is not PNG, JPEG, GIF or WebP`);
    } else if (images.length >= MaxMessageImages) {
      refused.push(`${name}: a message carries at most ${MaxMessageImages} images`);
    } else if (f.bytes.length > MaxMessageImageBytes) {
      refused.push(`${name} is over ${MaxMessageImageBytes >> 20} MiB`);
    } else if (total + f.bytes.length > MaxMessageImagesBytes) {
      refused.push(`${name}: the images would be over ${MaxMessageImagesBytes >> 20} MiB together`);
    } else {
      const data = base64(f.bytes);
      images.push({ key: key(), name, mime, size: f.bytes.length, data, url: `data:${mime};base64,${data}` });
      total += f.bytes.length;
    }
  }
  return { images, note: refused.length > 0 ? `Not attached: ${refused.join("; ")}` : "" };
}

/**
 * restoredImages puts a refused send's images back ahead of any attached
 * since, up to the limit, as restoredDraft does its words.
 */
export function restoredImages(refused: readonly DraftImage[], since: readonly DraftImage[]): DraftImage[] {
  const out: DraftImage[] = [];
  let total = 0;
  for (const img of [...refused, ...since]) {
    if (out.length >= MaxMessageImages || total + img.size > MaxMessageImagesBytes) continue;
    if (out.some((o) => o.key === img.key)) continue;
    out.push(img);
    total += img.size;
  }
  return out;
}

/** An image the page sent, kept for the page's life by its message's id. */
export interface SentImage {
  name: string;
  url: string;
}

/**
 * sentImages is what this page keeps of the images it sent, by message
 * id, in memory only: never storage, the URL or the console. A reload
 * drops it, and the transcript then draws chips.
 */
export class SentImages {
  #byID = new Map<string, SentImage[]>();
  #listeners = new Set<() => void>();

  keep(id: string, images: readonly DraftImage[]): void {
    if (images.length === 0) return;
    this.#byID.set(id, images.map((img) => ({ name: img.name, url: img.url })));
    for (const l of this.#listeners) l();
  }

  /** Moves what was kept under a key to the id the server answered. */
  rename(from: string, to: string): void {
    if (from === to) return;
    const kept = this.#byID.get(from);
    if (!kept) return;
    this.#byID.delete(from);
    this.#byID.set(to, kept);
    for (const l of this.#listeners) l();
  }

  get(id: string | undefined): SentImage[] {
    return (id && this.#byID.get(id)) || [];
  }

  subscribe(fn: () => void): () => void {
    this.#listeners.add(fn);
    return () => this.#listeners.delete(fn);
  }
}

/** A file a message carried, as the server names it. */
export interface AttachmentRef {
  sha256: string;
  name: string;
  mime: string;
  size: number;
}

/**
 * shown pairs a message's attachments with what the page holds of them:
 * the images it sent, by position, and a chip for every other file. A
 * message the page sent but the server has not named yet (a pending
 * echo) draws its kept images alone.
 */
export function shown(refs: readonly AttachmentRef[] | undefined, kept: readonly SentImage[]): { images: SentImage[]; chips: AttachmentRef[] } {
  if (!refs || refs.length === 0) return { images: [...kept], chips: [] };
  const images: SentImage[] = [];
  const chips: AttachmentRef[] = [];
  refs.forEach((ref, i) => {
    const k = kept[i];
    if (k && ref.mime.startsWith("image/")) images.push(k);
    else chips.push(ref);
  });
  return { images, chips };
}

/** sizeLabel is a file's size for a person: bytes, KB or MB. */
export function sizeLabel(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${Math.round(n / 1024)} KB`;
  return `${(n / (1024 * 1024)).toFixed(1)} MB`;
}

/**
 * mayNotReadImages says whether the session's model is listed and not
 * among those taking image input. A model the list does not hold gets no
 * note, and the note never refuses a send.
 *
 * @decision(DL-207)
 */
export function mayNotReadImages(model: string | undefined, providers: readonly { models: string[]; image_input?: string[] | null }[] | undefined): boolean {
  if (!model || !providers) return false;
  const bare = model.split("#")[0];
  for (const p of providers) {
    if (p.models.includes(bare)) return !(p.image_input ?? []).includes(bare);
  }
  return false;
}
