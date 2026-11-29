import { describe, expect, it } from "vitest";
import {
  MaxMessageImageBytes,
  MaxMessageImages,
  SentImages,
  admit,
  base64,
  imageType,
  mayNotReadImages,
  restoredImages,
  shown,
  sizeLabel,
} from "./attachments";

/**
 * What a draft takes, what the page keeps of what it sent, and what a
 * message draws of its files.
 *
 * @decision(DL-204) @decision(DL-206) @decision(DL-207)
 */
const png = (n = 8) => new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, ...new Array(n).fill(1)]);
const jpeg = new Uint8Array([0xff, 0xd8, 0xff, 0xe0, 1, 2]);
const gif = new Uint8Array([0x47, 0x49, 0x46, 0x38, 0x39, 0x61, 1]);
const webp = new Uint8Array([0x52, 0x49, 0x46, 0x46, 0, 0, 0, 0, 0x57, 0x45, 0x42, 0x50]);
const bmp = new Uint8Array([0x42, 0x4d, 1, 2, 3]);

describe("typing an image", () => {
  it("reads the type from the first bytes, as the server does", () => {
    expect(imageType(png())).toBe("image/png");
    expect(imageType(jpeg)).toBe("image/jpeg");
    expect(imageType(gif)).toBe("image/gif");
    expect(imageType(webp)).toBe("image/webp");
    expect(imageType(bmp)).toBe("");
  });

  it("encodes standard base64, a large file included", () => {
    const big = new Uint8Array(100_000).map((_, i) => i % 251);
    expect(atob(base64(big)).length).toBe(big.length);
    expect(base64(new Uint8Array([1, 2, 3]))).toBe("AQID");
  });
});

describe("admitting files into a draft", () => {
  let n = 0;
  const key = () => `k${++n}`;

  it("takes images as far as the limits allow and names what it left out", () => {
    const r = admit([], [
      { name: "a.png", bytes: png() },
      { name: "diagram.bmp", bytes: bmp },
      { name: "b.jpg", bytes: jpeg },
    ], key);
    expect(r.images.map((i) => [i.name, i.mime])).toEqual([["a.png", "image/png"], ["b.jpg", "image/jpeg"]]);
    expect(r.images[0].url.startsWith("data:image/png;base64,")).toBe(true);
    expect(r.note).toBe("Not attached: diagram.bmp is not PNG, JPEG, GIF or WebP");
  });

  it("holds the count and the sizes", () => {
    const four = admit([], Array.from({ length: MaxMessageImages + 1 }, (_, i) => ({ name: `${i}.png`, bytes: png() })), key);
    expect(four.images).toHaveLength(MaxMessageImages);
    expect(four.note).toContain("4.png: a message carries at most 4 images");
    const huge = admit([], [{ name: "huge.png", bytes: png(MaxMessageImageBytes) }], key);
    expect(huge.images).toHaveLength(0);
    expect(huge.note).toContain("huge.png is over 10 MiB");
    const nine = png(9 * 1024 * 1024);
    const together = admit([], [{ name: "x.png", bytes: nine }, { name: "y.png", bytes: nine }, { name: "z.png", bytes: nine }], key);
    expect(together.images).toHaveLength(2);
    expect(together.note).toContain("z.png: the images would be over 20 MiB together");
  });

  it("puts a refused send's images back ahead of ones attached since", () => {
    const a = admit([], [{ name: "a.png", bytes: png() }], key).images;
    const b = admit([], [{ name: "b.png", bytes: png() }], key).images;
    expect(restoredImages(a, b).map((i) => i.name)).toEqual(["a.png", "b.png"]);
    const many = admit([], Array.from({ length: 4 }, (_, i) => ({ name: `${i}.png`, bytes: png() })), key).images;
    expect(restoredImages(a, many).map((i) => i.name)).toEqual(["a.png", "0.png", "1.png", "2.png"]);
  });
});

describe("what the page keeps of what it sent", () => {
  it("keeps images by message id, follows a renamed id, and tells its readers", () => {
    const sent = new SentImages();
    let told = 0;
    const off = sent.subscribe(() => told++);
    const [img] = admit([], [{ name: "a.png", bytes: png() }], () => "k").images;
    sent.keep("msg_key", [img]);
    expect(sent.get("msg_key")).toEqual([{ name: "a.png", url: img.url }]);
    sent.rename("msg_key", "msg_server");
    expect(sent.get("msg_key")).toEqual([]);
    expect(sent.get("msg_server")).toHaveLength(1);
    expect(sent.get(undefined)).toEqual([]);
    expect(told).toBe(2);
    off();
  });

  it("draws the images it holds and a chip for every other file", () => {
    const kept = [{ name: "a.png", url: "data:image/png;base64,AA==" }];
    const refs = [
      { sha256: "a".repeat(64), name: "a.png", mime: "image/png", size: 2048 },
      { sha256: "b".repeat(64), name: "notes.pdf", mime: "application/pdf", size: 10 },
    ];
    expect(shown(refs, kept)).toEqual({ images: kept, chips: [refs[1]] });
    // After a reload the page holds none: every file is a chip.
    expect(shown(refs, [])).toEqual({ images: [], chips: refs });
    // A pending echo has no names from the server yet.
    expect(shown(undefined, kept)).toEqual({ images: kept, chips: [] });
  });

  it("says a size for a person", () => {
    expect(sizeLabel(512)).toBe("512 B");
    expect(sizeLabel(240_000)).toBe("234 KB");
    expect(sizeLabel(3_400_000)).toBe("3.2 MB");
  });
});

// @decision(DL-207)
describe("whether the model may not read images", () => {
  const providers = [{ models: ["p/vision", "p/text"], image_input: ["p/vision"] }];

  it("says so only for a listed model without image input", () => {
    expect(mayNotReadImages("p/text", providers)).toBe(true);
    expect(mayNotReadImages("p/text#high", providers)).toBe(true);
    expect(mayNotReadImages("p/vision", providers)).toBe(false);
    expect(mayNotReadImages("p/custom", providers)).toBe(false);
    expect(mayNotReadImages("p/text", undefined)).toBe(false);
  });
});
