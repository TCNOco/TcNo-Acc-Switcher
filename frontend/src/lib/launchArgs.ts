/**
 * Splits arguments the way Windows does for a shortcut, closely enough to tell whether an
 * argument is already present. The backend does the real split when it launches.
 */
export function splitLaunchArgs(s: string): string[] {
  const out: string[] = [];
  let cur = "";
  let inArg = false;
  let inQuote = false;
  for (let i = 0; i < s.length; i++) {
    const c = s[i];
    if (c === "\\") {
      let n = 0;
      while (i < s.length && s[i] === "\\") {
        n++;
        i++;
      }
      inArg = true;
      if (s[i] === '"') {
        cur += "\\".repeat(Math.floor(n / 2));
        if (n % 2 === 1) {
          cur += '"';
          continue;
        }
      } else {
        cur += "\\".repeat(n);
      }
      i--;
    } else if (c === '"') {
      inArg = true;
      if (inQuote && s[i + 1] === '"') {
        cur += '"';
        i++;
        continue;
      }
      inQuote = !inQuote;
    } else if ((c === " " || c === "\t") && !inQuote) {
      if (inArg) {
        out.push(cur);
        cur = "";
        inArg = false;
      }
    } else {
      inArg = true;
      cur += c;
    }
  }
  if (inArg) out.push(cur);
  return out;
}

/** True when every word of `arg` already appears, in order, in `args`. */
export function hasLaunchArg(args: string, arg: string): boolean {
  const have = splitLaunchArgs(args).map((a) => a.toLowerCase());
  const want = splitLaunchArgs(arg).map((a) => a.toLowerCase());
  if (want.length === 0) return true;
  for (let i = 0; i + want.length <= have.length; i++) {
    if (want.every((w, j) => have[i + j] === w)) return true;
  }
  return false;
}

/** Adds `arg` to the end of `args` unless it is already there. */
export function appendLaunchArg(args: string, arg: string): string {
  const a = arg.trim();
  if (!a || hasLaunchArg(args, a)) return args;
  const base = args.trimEnd();
  return base ? `${base} ${a}` : a;
}
