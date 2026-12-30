/* Generated Karsis TypeScript runtime (karsis_runtime.ts) */

export class KarsisFault extends Error {
  constructor(message = "Karsis contract fault") {
    super(message);
    this.name = "KarsisFault";
  }
}

export function karsisFault(msg = "Karsis contract fault"): never {
  throw new KarsisFault(msg);
}

export const KarsisIOErr = {
  OK: 0,
  END_OF_FILE: 1,
  END_OF_DIR: 2,
  NOT_FOUND: 3,
  PERMISSION_DENIED: 4,
  ALREADY_EXISTS: 5,
  IS_DIR: 6,
  NOT_DIR: 7,
  NOT_EMPTY: 8,
  NO_SPACE: 9,
  ADDR_IN_USE: 10,
  CONN_REFUSED: 11,
  CONN_RESET: 12,
  BROKEN_PIPE: 13,
  TIMED_OUT: 14,
  CLOSED: 15,
  BUSY: 16,
  TABLE_FULL: 17,
  LIMIT_EXCEEDED: 18,
  BUFFER_TOO_SMALL: 19,
  INVALID_ARG: 20,
  IO_FAIL: 21,
} as const;

export const KarsisConvErr = {
  OK: 0,
  EMPTY: 1,
  INVALID_SYNTAX: 2,
  OVERFLOW: 3,
  BUFFER_TOO_SMALL: 4,
} as const;

export interface KarsisRef<T> {
  value: T;
}

export function karsisRef<T>(value: T): KarsisRef<T> {
  return { value };
}

export interface KarsisOpt<T> {
  value: T;
  valid: boolean;
}

export function karsisNone<T>(zero: T): KarsisOpt<T> {
  return { value: zero, valid: false };
}

export function karsisSome<T>(value: T): KarsisOpt<T> {
  return { value, valid: true };
}

export interface KarsisView<T> {
  data: T[];
  offset: number;
  len: number;
}

export function karsisViewFromArray<T>(arr: T[]): KarsisView<T> {
  return { data: arr, offset: 0, len: arr.length };
}

const _utf8Encoder = typeof TextEncoder !== "undefined" ? new TextEncoder() : undefined;
const _utf8Decoder = typeof TextDecoder !== "undefined" ? new TextDecoder("utf-8", { fatal: false }) : undefined;

export function karsisViewFromString(s: string): KarsisView<number> {
  if (_utf8Encoder) {
    const u8 = _utf8Encoder.encode(s);
    return { data: Array.from(u8), offset: 0, len: u8.length };
  }
  const bytes: number[] = [];
  for (let i = 0; i < s.length; i++) {
    let cp = s.charCodeAt(i);
    if (cp >= 0xd800 && cp <= 0xdbff && i + 1 < s.length) {
      const lo = s.charCodeAt(i + 1);
      if (lo >= 0xdc00 && lo <= 0xdfff) {
        cp = 0x10000 + (((cp - 0xd800) << 10) | (lo - 0xdc00));
        i++;
      }
    }
    if (cp < 0x80) {
      bytes.push(cp);
    } else if (cp < 0x800) {
      bytes.push(0xc0 | (cp >> 6), 0x80 | (cp & 0x3f));
    } else if (cp < 0x10000) {
      bytes.push(0xe0 | (cp >> 12), 0x80 | ((cp >> 6) & 0x3f), 0x80 | (cp & 0x3f));
    } else {
      bytes.push(
        0xf0 | (cp >> 18),
        0x80 | ((cp >> 12) & 0x3f),
        0x80 | ((cp >> 6) & 0x3f),
        0x80 | (cp & 0x3f),
      );
    }
  }
  return { data: bytes, offset: 0, len: bytes.length };
}

export function karsisSubView<T>(v: KarsisView<T>, lo: number, hi: number): KarsisView<T> {
  if (lo < 0 || hi < lo || hi > v.len) karsisFault("view slice out of bounds");
  return { data: v.data, offset: v.offset + lo, len: hi - lo };
}

export function karsisCloneArray<T>(arr: T[]): T[] {
  return arr.map((x) => (Array.isArray(x) ? karsisCloneArray(x) : karsisCloneValue(x))) as T[];
}

export function karsisCloneValue<T>(v: T): T {
  if (Array.isArray(v)) {
    return v.map((x) => karsisCloneValue(x)) as unknown as T;
  }
  if (v instanceof DataView) {
    return new DataView(v.buffer.slice(v.byteOffset, v.byteOffset + v.byteLength)) as unknown as T;
  }
  if (ArrayBuffer.isView(v)) {
    return (v as unknown as { slice: () => T }).slice();
  }
  if (v instanceof KarsisSlot) {
    const out = new KarsisSlot<unknown>();
    const raw = v as unknown as { entries: Array<{ occupied: boolean; gen: number; value: unknown }>; live: number };
    const outRaw = out as unknown as { entries: Array<{ occupied: boolean; gen: number; value: unknown }>; live: number };
    outRaw.entries = raw.entries.map((e) => ({
      occupied: e.occupied,
      gen: e.gen,
      value: karsisCloneValue(e.value),
    }));
    outRaw.live = raw.live;
    return out as unknown as T;
  }
  if (v !== null && typeof v === "object") {
    const out = Object.create(Object.getPrototypeOf(v));
    for (const k of Object.keys(v)) {
      out[k] = karsisCloneValue((v as Record<string, unknown>)[k]);
    }
    return out as T;
  }
  return v;
}

export function karsisViewToString(v: KarsisView<number>): string {
  if (_utf8Decoder) {
    const u8 = new Uint8Array(v.len);
    for (let i = 0; i < v.len; i++) {
      u8[i] = v.data[v.offset + i] & 0xff;
    }
    return _utf8Decoder.decode(u8);
  }
  let out = "";
  let i = 0;
  while (i < v.len) {
    const b0 = v.data[v.offset + i] & 0xff;
    if (b0 < 0x80) {
      out += String.fromCharCode(b0);
      i++;
    } else if ((b0 & 0xe0) === 0xc0 && i + 1 < v.len) {
      const b1 = v.data[v.offset + i + 1] & 0xff;
      out += String.fromCharCode(((b0 & 0x1f) << 6) | (b1 & 0x3f));
      i += 2;
    } else if ((b0 & 0xf0) === 0xe0 && i + 2 < v.len) {
      const b1 = v.data[v.offset + i + 1] & 0xff;
      const b2 = v.data[v.offset + i + 2] & 0xff;
      out += String.fromCharCode(((b0 & 0x0f) << 12) | ((b1 & 0x3f) << 6) | (b2 & 0x3f));
      i += 3;
    } else if ((b0 & 0xf8) === 0xf0 && i + 3 < v.len) {
      const b1 = v.data[v.offset + i + 1] & 0xff;
      const b2 = v.data[v.offset + i + 2] & 0xff;
      const b3 = v.data[v.offset + i + 3] & 0xff;
      let cp = ((b0 & 0x07) << 18) | ((b1 & 0x3f) << 12) | ((b2 & 0x3f) << 6) | (b3 & 0x3f);
      cp -= 0x10000;
      out += String.fromCharCode(0xd800 + (cp >> 10), 0xdc00 + (cp & 0x3ff));
      i += 4;
    } else {
      out += "\ufffd";
      i++;
    }
  }
  return out;
}

export class KarsisVec<T> {
  items: T[] = [];

  constructor(initial?: T[]) {
    if (initial) this.items = [...initial];
  }

  push(val: T): number {
    this.items.push(val);
    return this.items.length - 1;
  }

  pop(): KarsisOpt<T> {
    if (this.items.length === 0) return { value: undefined as unknown as T, valid: false };
    return { value: this.items.pop() as T, valid: true };
  }

  reserve(_n: number): void {}

  get(idx: number): T {
    if (idx < 0 || idx >= this.items.length) karsisFault("vec index out of bounds");
    return this.items[idx];
  }

  set(idx: number, val: T): void {
    if (idx < 0 || idx >= this.items.length) karsisFault("vec index out of bounds");
    this.items[idx] = val;
  }

  tryGet(idx: number): KarsisOpt<T> {
    if (idx < 0 || idx >= this.items.length) {
      return { value: undefined as unknown as T, valid: false };
    }
    return { value: this.items[idx], valid: true };
  }

  len(): number {
    return this.items.length;
  }

  capacity(): number {
    return this.items.length;
  }

  isEmpty(): boolean {
    return this.items.length === 0;
  }

  clear(): void {
    this.items.length = 0;
  }

  slice(lo: number, hi: number): KarsisView<T> {
    if (lo < 0 || hi < lo || hi > this.items.length) karsisFault("vec slice out of bounds");
    return { data: this.items, offset: lo, len: hi - lo };
  }
}

export interface KarsisSlotHandle {
  idx: number;
  gen: number;
  instanceId: number;
}

let nextSlotInstanceId = 1;

export class KarsisSlot<T> {
  readonly instanceId: number;
  private entries: Array<{ occupied: boolean; gen: number; value: T }> = [];
  private live = 0;

  constructor() {
    this.instanceId = nextSlotInstanceId++;
  }

  private valid(h: KarsisSlotHandle): boolean {
    return (
      h.instanceId === this.instanceId &&
      h.idx >= 0 &&
      h.idx < this.entries.length &&
      this.entries[h.idx].occupied &&
      this.entries[h.idx].gen === h.gen
    );
  }

  insert(val: T): KarsisSlotHandle {
    for (let i = 0; i < this.entries.length; i++) {
      if (!this.entries[i].occupied) {
        this.entries[i].occupied = true;
        this.entries[i].value = val;
        this.live++;
        return { idx: i, gen: this.entries[i].gen, instanceId: this.instanceId };
      }
    }
    const idx = this.entries.length;
    this.entries.push({ occupied: true, gen: 1, value: val });
    this.live++;
    return { idx, gen: 1, instanceId: this.instanceId };
  }

  get(h: KarsisSlotHandle): T {
    if (!this.valid(h)) karsisFault("stale or invalid slot handle");
    return this.entries[h.idx].value;
  }

  set(h: KarsisSlotHandle, val: T): void {
    if (!this.valid(h)) karsisFault("stale or invalid slot handle");
    this.entries[h.idx].value = val;
  }

  tryGet(h: KarsisSlotHandle): KarsisOpt<T> {
    if (!this.valid(h)) return { value: undefined as unknown as T, valid: false };
    return { value: this.entries[h.idx].value, valid: true };
  }

  contains(h: KarsisSlotHandle): boolean {
    return this.valid(h);
  }

  remove(h: KarsisSlotHandle): boolean {
    if (!this.valid(h)) return false;
    this.entries[h.idx].occupied = false;
    this.entries[h.idx].gen++;
    this.live--;
    return true;
  }

  liveCount(): number {
    return this.live;
  }

  isEmpty(): boolean {
    return this.live === 0;
  }

  capacity(): number {
    return this.entries.length;
  }

  clear(): void {
    for (const e of this.entries) {
      if (e.occupied) {
        e.occupied = false;
        e.gen++;
      }
    }
    this.live = 0;
  }

  forEach(cb: (h: KarsisSlotHandle, val: T) => void): void {
    for (let i = 0; i < this.entries.length; i++) {
      const e = this.entries[i];
      if (e.occupied) cb({ idx: i, gen: e.gen, instanceId: this.instanceId }, e.value);
    }
  }

  *[Symbol.iterator](): Generator<[KarsisSlotHandle, T]> {
    for (let i = 0; i < this.entries.length; i++) {
      const e = this.entries[i];
      if (e.occupied) yield [{ idx: i, gen: e.gen, instanceId: this.instanceId }, e.value];
    }
  }
}

export class KarsisStrBuf {
  private bytes: number[] = [];
  private code = 0;

  constructor(private readonly maxLen: number) {}

  len(): number {
    return this.bytes.length;
  }

  err(): number {
    return this.code;
  }

  raw(): number[] {
    const out = new Array<number>(this.maxLen).fill(0);
    for (let i = 0; i < this.bytes.length && i < this.maxLen; i++) {
      out[i] = this.bytes[i] & 0xff;
    }
    return out;
  }

  reset(): void {
    this.bytes = [];
    this.code = 0;
  }

  str(s: KarsisView<number>): void {
    if (this.code !== 0) return;
    if (this.bytes.length + s.len > this.maxLen) {
      this.code = 4; // BUFFER_TOO_SMALL
      return;
    }
    for (let i = 0; i < s.len; i++) {
      this.bytes.push(s.data[s.offset + i] & 0xff);
    }
  }

  ch(c: number): void {
    if (this.code !== 0) return;
    if (this.bytes.length >= this.maxLen) {
      this.code = 4;
      return;
    }
    this.bytes.push(c & 0xff);
  }

  fmt(v: number | bigint | boolean): void {
    if (this.code !== 0) return;
    const sv = karsisViewFromString(String(v));
    if (this.bytes.length + sv.len > this.maxLen) {
      this.code = 4;
      return;
    }
    for (let i = 0; i < sv.len; i++) this.bytes.push(sv.data[i] & 0xff);
  }

  fmtRadix(v: number | bigint, base: number): void {
    if (this.code !== 0) return;
    if (base < 2 || base > 36) {
      this.code = 2; // INVALID_SYNTAX
      return;
    }
    const sv = karsisViewFromString(v.toString(base));
    if (this.bytes.length + sv.len > this.maxLen) {
      this.code = 4;
      return;
    }
    for (let i = 0; i < sv.len; i++) this.bytes.push(sv.data[i] & 0xff);
  }

  fmtFloat(v: number, precision: number): void {
    if (this.code !== 0) return;
    if (!Number.isFinite(v) || !Number.isFinite(precision)) {
      this.code = 2; // INVALID_SYNTAX
      return;
    }
    const p = Math.max(0, Math.min(100, Math.trunc(precision)));
    const sv = karsisViewFromString(v.toFixed(p));
    if (this.bytes.length + sv.len > this.maxLen) {
      this.code = 4;
      return;
    }
    for (let i = 0; i < sv.len; i++) this.bytes.push(sv.data[i] & 0xff);
  }
}

export function karsisPrint(s: KarsisView<number>, newline: boolean, stderr: boolean): number {
  const txt = karsisViewToString(s) + (newline ? "\n" : "");
  const proc = (globalThis as { process?: { stdout: { write: (x: string) => void }; stderr: { write: (x: string) => void } } }).process;
  if (proc) {
    (stderr ? proc.stderr : proc.stdout).write(txt);
  } else if (stderr) {
    console.error(txt.replace(/\n$/, ""));
  } else {
    console.log(txt.replace(/\n$/, ""));
  }
  return 0; // io.Err.OK
}

export function karsisCTEq<T>(a: KarsisView<T>, b: KarsisView<T>): boolean {
  if (a.len !== b.len) return false;
  let diff = 0n;
  for (let i = 0; i < a.len; i++) {
    diff |= BigInt(a.data[a.offset + i] as number | bigint | boolean) ^ BigInt(b.data[b.offset + i] as number | bigint | boolean);
  }
  return diff === 0n;
}

export function karsisCTIsZero<T>(a: KarsisView<T>): boolean {
  let acc = 0n;
  for (let i = 0; i < a.len; i++) {
    acc |= BigInt(a.data[a.offset + i] as number | bigint | boolean);
  }
  return acc === 0n;
}

export function karsisCTWipe<T>(dst: KarsisView<T>): void {
  for (let i = 0; i < dst.len; i++) {
    dst.data[dst.offset + i] = 0 as unknown as T;
  }
}

export function karsisSliceSplitAt<T>(buf: KarsisView<T>, mid: number): [KarsisView<T>, KarsisView<T>] {
  if (mid < 0 || mid > buf.len) {
    karsisFault("slice.splitAt out of bounds");
  }
  return [
    { data: buf.data, offset: buf.offset, len: mid },
    { data: buf.data, offset: buf.offset + mid, len: buf.len - mid },
  ];
}

export function karsisSliceCopy<T>(dst: KarsisView<T>, src: KarsisView<T>): void {
  const n = Math.min(dst.len, src.len);
  if (dst.data === src.data && dst.offset > src.offset) {
    for (let i = n - 1; i >= 0; i--) {
      dst.data[dst.offset + i] = src.data[src.offset + i];
    }
  } else {
    for (let i = 0; i < n; i++) {
      dst.data[dst.offset + i] = src.data[src.offset + i];
    }
  }
}

export function karsisSliceFill<T>(dst: KarsisView<T>, val: T): void {
  for (let i = 0; i < dst.len; i++) {
    dst.data[dst.offset + i] = val;
  }
}

export function karsisSliceEq<T>(a: KarsisView<T>, b: KarsisView<T>): boolean {
  if (a.len !== b.len) return false;
  for (let i = 0; i < a.len; i++) {
    if (a.data[a.offset + i] !== b.data[b.offset + i]) return false;
  }
  return true;
}

export function karsisSliceShiftLeft<T>(buf: KarsisView<T>, offset: number): void {
  if (offset < 0 || offset > buf.len) karsisFault("slice.shiftLeft offset out of bounds");
  const rem = buf.len - offset;
  for (let i = 0; i < rem; i++) {
    buf.data[buf.offset + i] = buf.data[buf.offset + i + offset];
  }
  for (let i = rem; i < buf.len; i++) {
    buf.data[buf.offset + i] = 0 as unknown as T;
  }
}

export function karsisSliceCStrLen(buf: KarsisView<number>): number {
  for (let i = 0; i < buf.len; i++) {
    if (buf.data[buf.offset + i] === 0) return i;
  }
  return buf.len;
}

export function karsisSliceFind<T>(haystack: KarsisView<T>, needle: T): KarsisOpt<number> {
  for (let i = 0; i < haystack.len; i++) {
    if (haystack.data[haystack.offset + i] === needle) return { value: i, valid: true };
  }
  return { value: 0, valid: false };
}

export function karsisSliceStartsWith<T>(haystack: KarsisView<T>, prefix: KarsisView<T>): boolean {
  if (haystack.len < prefix.len) return false;
  for (let i = 0; i < prefix.len; i++) {
    if (haystack.data[haystack.offset + i] !== prefix.data[prefix.offset + i]) return false;
  }
  return true;
}

export function karsisSliceEndsWith<T>(haystack: KarsisView<T>, suffix: KarsisView<T>): boolean {
  if (haystack.len < suffix.len) return false;
  const start = haystack.len - suffix.len;
  for (let i = 0; i < suffix.len; i++) {
    if (haystack.data[haystack.offset + start + i] !== suffix.data[suffix.offset + i]) return false;
  }
  return true;
}

export function karsisSliceFindSub<T>(haystack: KarsisView<T>, needle: KarsisView<T>): KarsisOpt<number> {
  if (needle.len === 0) return { value: 0, valid: true };
  for (let i = 0; i <= haystack.len - needle.len; i++) {
    let ok = true;
    for (let j = 0; j < needle.len; j++) {
      if (haystack.data[haystack.offset + i + j] !== needle.data[needle.offset + j]) {
        ok = false;
        break;
      }
    }
    if (ok) return { value: i, valid: true };
  }
  return { value: 0, valid: false };
}

export function karsisRange(a: number, b: number): number[];
export function karsisRange(a: bigint, b: bigint): bigint[];
export function karsisRange(a: number | bigint, b: number | bigint): any[] {
  const out: any[] = [];
  if (typeof a === "bigint" || typeof b === "bigint") {
    const ba = BigInt(a);
    const bb = BigInt(b);
    if (ba <= bb) {
      for (let i = ba; i <= bb; i++) out.push(i);
    } else {
      for (let i = ba; i >= bb; i--) out.push(i);
    }
    return out;
  }
  if (a <= b) {
    for (let i = a; i <= b; i++) out.push(i);
  } else {
    for (let i = a; i >= b; i--) out.push(i);
  }
  return out;
}

export function karsisSliceSwap<T>(a: KarsisRef<T>, b: KarsisRef<T>): void {
  const tmp = a.value;
  a.value = b.value;
  b.value = tmp;
}

export function karsisFloatToI64(x: number): bigint {
  if (!Number.isFinite(x)) return 0n;
  return BigInt.asIntN(64, BigInt(Math.trunc(x)));
}

// Matches C17 wrapping conversion semantics: truncates toward zero and wraps to 64-bit unsigned.
export function karsisFloatToU64(x: number): bigint {
  if (!Number.isFinite(x)) return 0n;
  return BigInt.asUintN(64, BigInt(Math.trunc(x)));
}

export function karsisDivInt(a: number, b: number): number {
  if (b === 0) karsisFault("division by zero");
  return Math.trunc(a / b);
}

export function karsisDivBig(a: bigint, b: bigint): bigint {
  if (b === 0n) karsisFault("division by zero");
  return a / b;
}

export function karsisModInt(a: number, b: number): number {
  if (b === 0) karsisFault("division by zero");
  return a % b;
}

export function karsisModBig(a: bigint, b: bigint): bigint {
  if (b === 0n) karsisFault("division by zero");
  return a % b;
}

export function karsisConvParse(s: KarsisView<number>, isBool: true, isFloat?: boolean, isBig?: boolean): [boolean, number];
export function karsisConvParse(s: KarsisView<number>, isBool: false, isFloat: true, isBig?: boolean, lo?: number, hi?: number): [number, number];
export function karsisConvParse(s: KarsisView<number>, isBool: false, isFloat: false, isBig: true, lo?: bigint, hi?: bigint): [bigint, number];
export function karsisConvParse(s: KarsisView<number>, isBool?: false, isFloat?: false, isBig?: false, lo?: number, hi?: number): [number, number];
export function karsisConvParse(s: KarsisView<number>, isBool = false, isFloat = false, isBig = false, lo?: number | bigint, hi?: number | bigint): [any, number] {
  const txt = karsisViewToString(s);
  if (txt.length === 0) return [isBool ? false : isBig ? 0n : 0, 1]; // EMPTY
  if (isBool) {
    if (txt === "true") return [true, 0];
    if (txt === "false") return [false, 0];
    return [false, 2]; // INVALID_SYNTAX
  }
  if (isFloat) {
    if (!/^-?[0-9]+(?:\.[0-9]+)?(?:[eE][+-]?[0-9]+)?$/.test(txt)) return [0, 2];
    const v = Number(txt);
    if (Number.isNaN(v)) return [0, 2];
    if (!Number.isFinite(v)) return [0, 3]; // OVERFLOW
    if (hi !== undefined && Math.abs(v) > Number(hi)) return [0, 3]; // OVERFLOW
    if (hi !== undefined) return [Math.fround(v), 0];
    return [v, 0];
  }
  const isUnsigned = lo !== undefined && BigInt(lo) >= 0n;
  if (isUnsigned) {
    if (!/^[0-9]+$/.test(txt)) return [isBig ? 0n : 0, 2];
  } else {
    if (!/^-?[0-9]+$/.test(txt)) return [isBig ? 0n : 0, 2];
  }
  if (isBig) {
    try {
      const bi = BigInt(txt);
      const min = lo !== undefined ? BigInt(lo) : -9223372036854775808n;
      const max = hi !== undefined ? BigInt(hi) : 9223372036854775807n;
      if (bi < min || bi > max) return [0n, 3]; // OVERFLOW
      return [bi, 0];
    } catch {
      return [0n, 3]; // OVERFLOW
    }
  }
  const n = Number(txt);
  if (!Number.isSafeInteger(n)) return [0, 3];
  if (lo !== undefined && n < Number(lo)) return [0, 3];
  if (hi !== undefined && n > Number(hi)) return [0, 3];
  return [n, 0];
}

export function karsisConvParseRadix(s: KarsisView<number>, base: number): [bigint, number] {
  if (base < 2 || base > 36) return [0n, 2]; // INVALID_SYNTAX
  const txt = karsisViewToString(s);
  if (txt.length === 0) return [0n, 1];
  const digits = "0123456789abcdefghijklmnopqrstuvwxyz";
  let acc = 0n;
  const b = BigInt(base);
  const maxU64 = 18446744073709551615n;
  for (let i = 0; i < txt.length; i++) {
    const idx = digits.indexOf(txt[i].toLowerCase());
    if (idx < 0 || idx >= base) return [0n, 2];
    acc = acc * b + BigInt(idx);
    if (acc > maxU64) return [0n, 3]; // OVERFLOW
  }
  return [acc, 0];
}

function karsisWriteStrToView(s: string, buf: KarsisView<number>): [number, number] {
  if (s.length > buf.len) return [0, 4]; // BUFFER_TOO_SMALL
  for (let i = 0; i < s.length; i++) {
    buf.data[buf.offset + i] = s.charCodeAt(i) & 0xff;
  }
  return [s.length, 0];
}

export function karsisConvFmt(v: number | bigint | boolean, buf: KarsisView<number>): [number, number] {
  return karsisWriteStrToView(String(v), buf);
}

export function karsisConvFmtRadix(v: number | bigint, base: number, buf: KarsisView<number>): [number, number] {
  if (base < 2 || base > 36) return [0, 2]; // INVALID_SYNTAX
  return karsisWriteStrToView(v.toString(base), buf);
}

export function karsisConvFmtFloat(v: number, precision: number, buf: KarsisView<number>): [number, number] {
  if (!Number.isFinite(v)) return [0, 2];
  const p = Math.max(0, Math.min(100, Math.trunc(precision)));
  return karsisWriteStrToView(v.toFixed(p), buf);
}

export function karsisMathCheckedAdd(a: number, b: number, lo: number, hi: number): [number, boolean];
export function karsisMathCheckedAdd(a: bigint, b: bigint, lo: bigint, hi: bigint): [bigint, boolean];
export function karsisMathCheckedAdd(a: number | bigint, b: number | bigint, lo: number | bigint, hi: number | bigint): [number | bigint, boolean] {
  const r = (a as any) + (b as any);
  if (r < lo || r > hi) return [typeof a === "bigint" ? 0n : 0, true];
  return [r, false];
}

export function karsisMathCheckedSub(a: number, b: number, lo: number, hi: number): [number, boolean];
export function karsisMathCheckedSub(a: bigint, b: bigint, lo: bigint, hi: bigint): [bigint, boolean];
export function karsisMathCheckedSub(a: number | bigint, b: number | bigint, lo: number | bigint, hi: number | bigint): [number | bigint, boolean] {
  const r = (a as any) - (b as any);
  if (r < lo || r > hi) return [typeof a === "bigint" ? 0n : 0, true];
  return [r, false];
}

export function karsisMathCheckedMul(a: number, b: number, lo: number, hi: number): [number, boolean];
export function karsisMathCheckedMul(a: bigint, b: bigint, lo: bigint, hi: bigint): [bigint, boolean];
export function karsisMathCheckedMul(a: number | bigint, b: number | bigint, lo: number | bigint, hi: number | bigint): [number | bigint, boolean] {
  const r = (a as any) * (b as any);
  if (r < lo || r > hi) return [typeof a === "bigint" ? 0n : 0, true];
  return [r, false];
}

export function karsisMathTryToI64(x: number): [bigint, boolean] {
  if (!Number.isFinite(x) || x < -9223372036854775808.0 || x >= 9223372036854775808.0) {
    return [0n, false];
  }
  return [BigInt(Math.trunc(x)), true];
}

export function karsisMathClampToI32(x: number, lo: number, hi: number): number {
  if (Number.isNaN(x) || x <= lo) {
    return lo | 0;
  }
  if (x >= hi) {
    return hi | 0;
  }
  return Math.trunc(x) | 0;
}

export interface KarsisTimeInstant {
  monoNs: bigint;
}

export interface KarsisTimeDuration {
  nanos: bigint;
}

export interface KarsisTimeSystemTime {
  secs: bigint;
  nanos: number;
}

export interface KarsisTimeDateTime {
  year: number;
  month: number;
  day: number;
  hour: number;
  min: number;
  sec: number;
  nanos: number;
}

export interface KarsisTimeDeadline {
  deadlineNs: bigint;
}

export interface KarsisAtomicBool {
  v: boolean;
}

export function karsisTimeNow(): KarsisTimeInstant {
  const ms = typeof performance !== "undefined" ? performance.now() : Date.now();
  return { monoNs: BigInt(Math.round(ms * 1_000_000)) };
}

export function karsisTimeUnixNow(): KarsisTimeSystemTime {
  const ms = Date.now();
  const secs = Math.floor(ms / 1000);
  const nanos = Math.round((ms - secs * 1000) * 1_000_000);
  return { secs: BigInt(secs), nanos };
}

export function karsisTimeDiff(end: KarsisTimeInstant, start: KarsisTimeInstant): [KarsisTimeDuration, boolean] {
  if (end.monoNs < start.monoNs) return [{ nanos: 0n }, true];
  return [{ nanos: end.monoNs - start.monoNs }, false];
}

export function karsisTimeFrom(val: bigint, unit: bigint): KarsisTimeDuration {
  if (unit <= 0n) karsisFault("time unit must be > 0");
  return { nanos: BigInt.asUintN(64, val * unit) };
}

export function karsisTimeSleep(d: KarsisTimeDuration): void {
  const ms = Number(d.nanos) / 1_000_000;
  if (ms <= 0) return;
  if (typeof SharedArrayBuffer !== "undefined" && typeof Atomics !== "undefined") {
    Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, ms);
    return;
  }
  const end = (typeof performance !== "undefined" ? performance.now() : Date.now()) + ms;
  while ((typeof performance !== "undefined" ? performance.now() : Date.now()) < end) {}
}

export function karsisOSArgc(): number {
  const g = globalThis as { process?: { argv?: string[] } };
  const argv = g.process && Array.isArray(g.process.argv) ? g.process.argv : [];
  return argv.length > 0 ? argv.length - 1 : 0;
}

export function karsisOSArgv(idx: number, dst: KarsisView<number>): [number, number] {
  const g = globalThis as { process?: { argv?: string[] } };
  const argv = g.process && Array.isArray(g.process.argv) ? g.process.argv : [];
  const i = idx + 1;
  if (i < 0 || i >= argv.length) {
    return [0, KarsisIOErr.INVALID_ARG];
  }
  const bytes = karsisViewFromString(argv[i]);
  if (bytes.len > dst.len) {
    return [0, KarsisIOErr.BUFFER_TOO_SMALL];
  }
  for (let k = 0; k < bytes.len; k++) {
    dst.data[dst.offset + k] = bytes.data[bytes.offset + k];
  }
  return [bytes.len, KarsisIOErr.OK];
}

export function karsisOSGetenv(name: KarsisView<number>, dst: KarsisView<number>): [number, number] {
  const g = globalThis as { process?: { env?: Record<string, string | undefined> } };
  const env = g.process && g.process.env ? g.process.env : undefined;
  if (!env) {
    return [0, KarsisIOErr.NOT_FOUND];
  }
  const key = karsisViewToString(name);
  const val = env[key];
  if (val === undefined) {
    return [0, KarsisIOErr.NOT_FOUND];
  }
  const bytes = karsisViewFromString(val);
  if (bytes.len > dst.len) {
    return [0, KarsisIOErr.BUFFER_TOO_SMALL];
  }
  for (let k = 0; k < bytes.len; k++) {
    dst.data[dst.offset + k] = bytes.data[bytes.offset + k];
  }
  return [bytes.len, KarsisIOErr.OK];
}

export function karsisOSRandomBytes(dst: KarsisView<number>): number {
  const g = globalThis as { crypto?: { getRandomValues?: (arr: Uint8Array) => Uint8Array } };
  const cryptoObj = g.crypto;
  if (!cryptoObj || typeof cryptoObj.getRandomValues !== "function") {
    return KarsisIOErr.IO_FAIL;
  }
  const u8 = new Uint8Array(dst.len);
  const chunk = 65536;
  for (let off = 0; off < u8.length; off += chunk) {
    cryptoObj.getRandomValues(u8.subarray(off, Math.min(off + chunk, u8.length)));
  }
  for (let i = 0; i < u8.length; i++) {
    dst.data[dst.offset + i] = u8[i];
  }
  return KarsisIOErr.OK;
}

export function karsisOSExit(code: number): never {
  const g = globalThis as { process?: { exit?: (c: number) => never }; Deno?: { exit?: (c: number) => never } };
  if (g.process && typeof g.process.exit === "function") {
    g.process.exit(code | 0);
  }
  if (g.Deno && typeof g.Deno.exit === "function") {
    g.Deno.exit(code | 0);
  }
  throw new Error(`karsis exit(${code | 0})`);
}

export function karsisNetIpv4(a: number, b: number, c: number, d: number): { octets: number[]; v6: boolean } {
  return {
    octets: [a & 0xff, b & 0xff, c & 0xff, d & 0xff, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0],
    v6: false,
  };
}

export function karsisDurationTo(d: KarsisTimeDuration, unit: bigint): bigint {
  if (unit <= 0n) karsisFault("time unit must be > 0");
  return d.nanos / unit;
}

export function karsisDurationIsZero(d: KarsisTimeDuration): boolean {
  return d.nanos === 0n;
}

export function karsisInstantElapsed(i: KarsisTimeInstant): KarsisTimeDuration {
  const now = karsisTimeNow();
  if (now.monoNs < i.monoNs) return { nanos: 0n };
  return { nanos: now.monoNs - i.monoNs };
}

export function karsisSystemTimeAsSecs(st: KarsisTimeSystemTime): bigint {
  return st.secs;
}

export function karsisSystemTimeSubsecNanos(st: KarsisTimeSystemTime): number {
  return st.nanos;
}

export function karsisTimeUtcNow(): KarsisTimeDateTime {
  return karsisSystemTimeToUTC(karsisTimeUnixNow());
}

export function karsisSystemTimeToUTC(st: KarsisTimeSystemTime): KarsisTimeDateTime {
  let days = st.secs / 86400n;
  let sod = st.secs % 86400n;
  if (sod < 0n) {
    sod += 86400n;
    days -= 1n;
  }
  const z = days + 719468n;
  const era = (z >= 0n ? z : z - 146096n) / 146097n;
  const doe = z - era * 146097n;
  const yoe = (doe - doe / 1460n + doe / 36524n - doe / 146096n) / 365n;
  let y = yoe + era * 400n;
  const doy = doe - (365n * yoe + yoe / 4n - yoe / 100n);
  const mp = (5n * doy + 2n) / 153n;
  const d = doy - (153n * mp + 2n) / 5n + 1n;
  const m = mp + (mp < 10n ? 3n : -9n);
  if (m <= 2n) y += 1n;
  return {
    year: Number(y),
    month: Number(m),
    day: Number(d),
    hour: Number(sod / 3600n),
    min: Number((sod % 3600n) / 60n),
    sec: Number(sod % 60n),
    nanos: st.nanos,
  };
}

export function karsisDateTimeToSystemTime(dt: KarsisTimeDateTime): KarsisTimeSystemTime {
  const y = BigInt(dt.year) - (dt.month <= 2 ? 1n : 0n);
  const era = (y >= 0n ? y : y - 399n) / 400n;
  const yoe = y - era * 400n;
  const m = BigInt(dt.month);
  const d = BigInt(dt.day);
  const doy = (153n * (m + (m > 2n ? -3n : 9n)) + 2n) / 5n + d - 1n;
  const doe = yoe * 365n + yoe / 4n - yoe / 100n + doy;
  const days = era * 146097n + doe - 719468n;
  const secs = days * 86400n + BigInt(dt.hour) * 3600n + BigInt(dt.min) * 60n + BigInt(dt.sec);
  return { secs, nanos: dt.nanos };
}

export function karsisTimeNoDeadline(): KarsisTimeDeadline {
  return { deadlineNs: 0n };
}

export function karsisTimeAfter(d: KarsisTimeDuration): KarsisTimeDeadline {
  const now = karsisTimeNow().monoNs;
  const maxU64 = (1n << 64n) - 1n;
  const sum = d.nanos > maxU64 - now ? maxU64 : now + d.nanos;
  return { deadlineNs: sum };
}

export function karsisDeadlineExpired(d: KarsisTimeDeadline): boolean {
  if (d.deadlineNs === 0n) return false;
  return karsisTimeNow().monoNs >= d.deadlineNs;
}

export function karsisDeadlineRemaining(d: KarsisTimeDeadline): [KarsisTimeDuration, boolean] {
  if (d.deadlineNs === 0n) return [{ nanos: 0n }, false];
  const now = karsisTimeNow().monoNs;
  if (now >= d.deadlineNs) return [{ nanos: 0n }, false];
  return [{ nanos: d.deadlineNs - now }, true];
}

export interface KarsisTimeCancel {
  deadline: KarsisTimeDeadline;
  flag: KarsisRef<KarsisAtomicBool> | null;
}

export function karsisTimeCancelNone(): KarsisTimeCancel {
  return { deadline: { deadlineNs: 0n }, flag: null };
}

export function karsisTimeCancelWithDeadline(deadline: KarsisTimeDeadline): KarsisTimeCancel {
  return { deadline, flag: null };
}

export function karsisTimeCancelWithFlag(deadline: KarsisTimeDeadline, flag: KarsisRef<KarsisAtomicBool>): KarsisTimeCancel {
  return { deadline, flag };
}

export function karsisCancelCancelled(c: KarsisTimeCancel): boolean {
  return c.flag !== null && c.flag.value.v;
}

export function karsisCancelExpired(c: KarsisTimeCancel): boolean {
  return karsisDeadlineExpired(c.deadline);
}

export function karsisCancelDone(c: KarsisTimeCancel): boolean {
  return karsisCancelCancelled(c) || karsisCancelExpired(c);
}

export function karsisCancelRemaining(c: KarsisTimeCancel): [KarsisTimeDuration, boolean] {
  if (karsisCancelCancelled(c)) return [{ nanos: 0n }, false];
  return karsisDeadlineRemaining(c.deadline);
}

export function karsisAtomicBoolLoad(b: KarsisAtomicBool): boolean {
  return b.v;
}

export function karsisAtomicBoolStore(b: KarsisAtomicBool, val: boolean): void {
  b.v = val;
}

export function karsisAtomicBoolSwap(b: KarsisAtomicBool, val: boolean): boolean {
  const old = b.v;
  b.v = val;
  return old;
}

export function karsisCTSelectSlice<T>(cond: boolean, dst: KarsisView<T>, a: KarsisView<T>, b: KarsisView<T>): void {
  if (dst.len < a.len || a.len !== b.len) karsisFault("ct.selectSlice length mismatch");
  for (let i = 0; i < a.len; i++) {
    dst.data[dst.offset + i] = cond ? a.data[a.offset + i] : b.data[b.offset + i];
  }
}

export function karsisCTXorSlice(dst: KarsisView<number>, a: KarsisView<number>, b: KarsisView<number>): void {
  if (dst.len < a.len || a.len !== b.len) karsisFault("ct.xorSlice length mismatch");
  for (let i = 0; i < a.len; i++) {
    dst.data[dst.offset + i] = a.data[a.offset + i] ^ b.data[b.offset + i];
  }
}

export function karsisCTCSwap<T>(cond: boolean, a: KarsisRef<T>, b: KarsisRef<T>): void {
  if (cond) {
    const tmp = a.value;
    a.value = b.value;
    b.value = tmp;
  }
}

export function karsisCTDeclassifySlice<T>(dst: KarsisView<T>, src: KarsisView<T>): void {
  karsisSliceCopy(dst, src);
}

function karsisCTRot(x: number | bigint, k: number | bigint, bits: number, left: boolean): number | bigint {
  if (typeof x === "bigint") {
    const bw = BigInt(bits);
    const mask = (1n << bw) - 1n;
    const ux = x & mask;
    const s = ((BigInt(k) % bw) + bw) % bw;
    if (s === 0n) return ux;
    return (left ? ((ux << s) | (ux >> (bw - s))) : ((ux >> s) | (ux << (bw - s)))) & mask;
  }
  const mask = bits - 1;
  const s = Number(k) & mask;
  const full = bits === 32 ? 0xffffffff : (1 << bits) - 1;
  const ux = (x & full) >>> 0;
  const r = left ? ((ux << s) | (ux >>> ((bits - s) & mask))) : ((ux >>> s) | (ux << ((bits - s) & mask)));
  return (r & full) >>> 0;
}

export function karsisCTRotl(x: number, k: number, bits?: number): number;
export function karsisCTRotl(x: bigint, k: number | bigint, bits?: number): bigint;
export function karsisCTRotl(x: number | bigint, k: number | bigint, bits = 32): number | bigint {
  return karsisCTRot(x, k, bits, true);
}

export function karsisCTRotr(x: number, k: number, bits?: number): number;
export function karsisCTRotr(x: bigint, k: number | bigint, bits?: number): bigint;
export function karsisCTRotr(x: number | bigint, k: number | bigint, bits = 32): number | bigint {
  return karsisCTRot(x, k, bits, false);
}

export function karsisAbsInt(x: number, minVal: number): number {
  if (x === minVal) karsisFault("overflow");
  return x < 0 ? -x : x;
}

export function karsisAbsBig(x: bigint): bigint {
  if (x === -9223372036854775808n) karsisFault("overflow");
  return x < 0n ? -x : x;
}

export function karsisFClamp(x: number, lo: number, hi: number): number {
  if (Number.isNaN(x) || Number.isNaN(lo) || Number.isNaN(hi) || lo > hi) return NaN;
  return Math.min(Math.max(x, lo), hi);
}

export function karsisMinBig(a: bigint, b: bigint): bigint {
  return a < b ? a : b;
}

export function karsisMaxBig(a: bigint, b: bigint): bigint {
  return a > b ? a : b;
}

export function karsisClampBig(x: bigint, lo: bigint, hi: bigint): bigint {
  return x < lo ? lo : x > hi ? hi : x;
}

export function karsisIOWrite(s: KarsisView<number>, stderr: boolean): [number, number] {
  const err = karsisPrint(s, false, stderr);
  return [s.len, err];
}

export function karsisIORead<T>(_buf: KarsisView<T>): [number, number] {
  throw new Error("io.read is not supported on TypeScript target");
}

export function karsisIOReadLine(_buf: KarsisView<number>): [number, number] {
  throw new Error("io.readLine is not supported on TypeScript target");
}

export function karsisIOTermInfo(): [{ cols: number; rows: number; isTty: boolean; supportsUtf8: boolean }, number] {
  const g: any = globalThis as any;
  const out = g.process && g.process.stdout;
  const isTty = !!(out && out.isTTY);
  const cols = (out && typeof out.columns === "number" && out.columns > 0) ? out.columns : 80;
  const rows = (out && typeof out.rows === "number" && out.rows > 0) ? out.rows : 24;
  return [{ cols, rows, isTty, supportsUtf8: true }, 0];
}

export async function* karsisIOReadStream(): AsyncGenerator<any> {
  throw new Error("io.readStream is not supported on TypeScript target");
}

export async function* karsisIOParseStream(_s: AsyncGenerator<any>, _delim: number): AsyncGenerator<any> {
  throw new Error("io.parseStream is not supported on TypeScript target");
}

export function karsisIOCopyN(_w: any, _r: any, _scratch: KarsisView<number>, _n: number): [number, number] {
  throw new Error("io.copyN is not supported on TypeScript target");
}

export function karsisIOWriteAll(_w: any, _data: KarsisView<number>): number {
  throw new Error("io.writeAll is not supported on TypeScript target");
}

export function karsisIOReadFull(_r: any, _buf: KarsisView<number>): number {
  throw new Error("io.readFull is not supported on TypeScript target");
}

export function karsisToBytes(dst: KarsisView<number>, val: number | bigint, byteWidth: number, bigEndian: boolean): void {
  if (dst.len < byteWidth) karsisFault("toBytes dst.len < byteWidth");
  let v = typeof val === "bigint" ? val : BigInt(val >>> 0);
  if (bigEndian) {
    for (let i = byteWidth - 1; i >= 0; i--) {
      dst.data[dst.offset + i] = Number(v & 0xffn);
      v >>= 8n;
    }
  } else {
    for (let i = 0; i < byteWidth; i++) {
      dst.data[dst.offset + i] = Number(v & 0xffn);
      v >>= 8n;
    }
  }
}

export function karsisFromBytes(src: KarsisView<number>, byteWidth: number, bigEndian: boolean, signed: boolean): number {
  return Number(karsisFromBytesBig(src, byteWidth, bigEndian, signed));
}

export function karsisFromBytesBig(src: KarsisView<number>, byteWidth: number, bigEndian: boolean, signed: boolean): bigint {
  if (src.len < byteWidth) karsisFault("fromBytes src.len < byteWidth");
  let v = 0n;
  if (bigEndian) {
    for (let i = 0; i < byteWidth; i++) {
      v = (v << 8n) | BigInt(src.data[src.offset + i] & 0xff);
    }
  } else {
    for (let i = byteWidth - 1; i >= 0; i--) {
      v = (v << 8n) | BigInt(src.data[src.offset + i] & 0xff);
    }
  }
  const bits = byteWidth * 8;
  return signed ? BigInt.asIntN(bits, v) : BigInt.asUintN(bits, v);
}

export function karsisCTAddCarry(a: number, b: number, carryIn: boolean, bits?: number): [number, boolean];
export function karsisCTAddCarry(a: bigint, b: bigint, carryIn: boolean, bits?: number): [bigint, boolean];
export function karsisCTAddCarry(a: number | bigint, b: number | bigint, carryIn: boolean, bits = 32): [any, boolean] {
  const mask = (1n << BigInt(bits)) - 1n;
  const sum = (BigInt(a) & mask) + (BigInt(b) & mask) + (carryIn ? 1n : 0n);
  const carry = (sum >> BigInt(bits)) !== 0n;
  const res = sum & mask;
  return [typeof a === "bigint" ? res : Number(res), carry];
}

export function karsisCTSubBorrow(a: number, b: number, borrowIn: boolean, bits?: number): [number, boolean];
export function karsisCTSubBorrow(a: bigint, b: bigint, borrowIn: boolean, bits?: number): [bigint, boolean];
export function karsisCTSubBorrow(a: number | bigint, b: number | bigint, borrowIn: boolean, bits = 32): [any, boolean] {
  const mask = (1n << BigInt(bits)) - 1n;
  const diff = (BigInt(a) & mask) - (BigInt(b) & mask) - (borrowIn ? 1n : 0n);
  const borrow = diff < 0n;
  const res = diff & mask;
  return [typeof a === "bigint" ? res : Number(res), borrow];
}

export function karsisCTWideningMul(a: number, b: number, bits?: number): [number, number];
export function karsisCTWideningMul(a: bigint, b: bigint, bits?: number): [bigint, bigint];
export function karsisCTWideningMul(a: number | bigint, b: number | bigint, bits = 32): [any, any] {
  const bw = BigInt(bits);
  const mask = (1n << bw) - 1n;
  const prod = (BigInt(a) & mask) * (BigInt(b) & mask);
  const lo = prod & mask;
  const hi = (prod >> bw) & mask;
  if (typeof a === "bigint") return [lo, hi];
  return [Number(lo), Number(hi)];
}
