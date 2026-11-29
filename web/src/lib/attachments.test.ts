import { describe, expect, it } from "vitest";
import {
  MaxMessageImageBytes,
  MaxMessageImages,
  SentImages,
  admit,
  cleanName,
  imageData,
  imageType,
  notAttached,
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

  it("takes the base64 out of a data: URL", () => {
    expect(imageData({ url: "data:image/png;base64,AQID" })).toBe("AQID");
  });
});

describe("admitting files into a draft", () => {
  const offer = (name: string, size: number, head: Uint8Array = png()) => ({ name, size, head });

  it("takes images as far as the limits allow, from their sizes and first bytes", () => {
    const r = admit([], [offer("a.png", 10), offer("diagram.bmp", 10, bmp), offer("b.jpg", 10, jpeg)]);
    expect(r.taken).toEqual([0, 2]);
    expect(notAttached(r.refused)).toBe("Not attached: diagram.bmp is not PNG, JPEG, GIF or WebP");
    expect(notAttached([])).toBe("");
  });

  it("holds the count and the sizes", () => {
    const five = admit([], Array.from({ length: MaxMessageImages + 1 }, (_, i) => offer(`${i}.png`, 10)));
    expect(five.taken).toHaveLength(MaxMessageImages);
    expect(five.refused[0]).toBe("4.png: a message carries at most 4 images");
    expect(admit([], [offer("huge.png", MaxMessageImageBytes + 1)]).refused[0]).toBe("huge.png is over 10 MiB");
    const nine = 9 * 1024 * 1024;
    const together = admit([{ size: nine }], [offer("y.png", nine), offer("z.png", nine)]);
    expect(together.taken).toEqual([0]);
    expect(together.refused[0]).toBe("z.png: the images would be over 20 MiB together");
  });

  it("cleans a name as the server checks it", () => {
    expect(cleanName("shot\u200e/one\\two\u0007.png")).toBe("shotonetwo.png");
    expect(new TextEncoder().encode(cleanName("画".repeat(200))).length).toBeLessThanOrEqual(255);
    expect(cleanName("画".repeat(200)).length).toBe(85);
  });

  it("puts a refused send's images back ahead of ones attached since", () => {
    const img = (key: string, size = 10) => ({ key, name: `${key}.png`, size, url: "data:image/png;base64,AA==" });
    expect(restoredImages([img("a")], [img("b")]).map((i) => i.key)).toEqual(["a", "b"]);
    const many = ["0", "1", "2", "3"].map((k) => img(k));
    expect(restoredImages([img("a")], many).map((i) => i.key)).toEqual(["a", "0", "1", "2"]);
  });
});

describe("what the page keeps of what it sent", () => {
  it("keeps images by message id, follows a renamed id, and tells its readers", () => {
    const sent = new SentImages();
    let told = 0;
    const off = sent.subscribe(() => told++);
    const img = { name: "a.png", url: "data:image/png;base64,AA==" };
    sent.keep("msg_key", [img]);
    expect(sent.get("msg_key")).toEqual([{ name: "a.png", url: img.url }]);
    sent.rename("msg_key", "msg_server");
    expect(sent.get("msg_key")).toEqual([]);
    expect(sent.get("msg_server")).toHaveLength(1);
    expect(sent.get(undefined)).toEqual([]);
    sent.forget("msg_server");
    expect(sent.get("msg_server")).toEqual([]);
    expect(told).toBe(3);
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
    expect(sizeLabel(1024 * 1024 - 100)).toBe("1.0 MB");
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
