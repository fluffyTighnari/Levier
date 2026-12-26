/** Small monotonic-ish ULID-compatible identifier generator. */
import { randomBytes } from "node:crypto";

const ALPHABET = "0123456789ABCDEFGHJKMNPQRSTVWXYZ";

function encodeTime(ms: number, length: number): string {
  let value = ms;
  const chars = new Array<string>(length).fill("0");
  for (let index = length - 1; index >= 0; index -= 1) {
    chars[index] = ALPHABET[value % 32]!;
    value = Math.floor(value / 32);
  }
  return chars.join("");
}

function encodeRandom(length: number): string {
  const bytes = randomBytes(length);
  let out = "";
  for (let index = 0; index < length; index += 1) {
    out += ALPHABET[bytes[index]! % 32]!;
  }
  return out;
}

let lastTime = -1;
let lastRandom = "";

export function newUlid(now = Date.now()): string {
  let time = Math.max(0, Math.floor(now));
  if (time <= lastTime) {
    time = lastTime;
    const chars = lastRandom.split("");
    for (let index = chars.length - 1; index >= 0; index -= 1) {
      const current = ALPHABET.indexOf(chars[index]!);
      if (current < 31) {
        chars[index] = ALPHABET[current + 1]!;
        lastRandom = chars.join("");
        return encodeTime(time, 10) + lastRandom;
      }
      chars[index] = ALPHABET[0]!;
    }
  }
  lastTime = time;
  lastRandom = encodeRandom(16);
  return encodeTime(time, 10) + lastRandom;
}
