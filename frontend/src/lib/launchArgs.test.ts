import { describe, expect, it } from "vitest";
import { appendLaunchArg, hasLaunchArg, splitLaunchArgs } from "./launchArgs";

describe("launchArgs", () => {
  it("splits like a Windows command line", () => {
    expect(splitLaunchArgs('-a "b c"  d\\"e')).toEqual(["-a", "b c", 'd"e']);
    expect(splitLaunchArgs("")).toEqual([]);
  });

  it("appends a suggestion once", () => {
    const base = "--launch-product=league_of_legends --launch-patchline=live";
    const next = appendLaunchArg(base, "--allow-direct-launch");
    expect(next).toBe(`${base} --allow-direct-launch`);
    expect(appendLaunchArg(next, "--allow-direct-launch")).toBe(next);
    expect(appendLaunchArg("", "-novid")).toBe("-novid");
    expect(appendLaunchArg("  ", "-novid")).toBe("-novid");
  });

  it("matches whole arguments, not substrings", () => {
    expect(hasLaunchArg("-novidx", "-novid")).toBe(false);
    expect(hasLaunchArg("-w 1920 -h 1080", "-h 1080")).toBe(true);
    expect(hasLaunchArg("-w 1080", "-h 1080")).toBe(false);
  });
});
