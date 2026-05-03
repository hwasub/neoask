import { describe, expect, test } from "bun:test";
import { mkdtemp } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import { renderSafetyStatus } from "../../src/commands/safety.js";
import { FallbackSafetyEngine } from "../../src/safety/fallback.js";
import { normalizeCommandForFallback } from "../../src/safety/normalize.js";
import { applySafetyDecision } from "../../src/safety/registry.js";
import { probeTirithVersion } from "../../src/safety/tirith.js";
import { parseTirithResult } from "../../src/safety/tirithParser.js";
import type { SafetyCheckResult, SafetyVerdict } from "../../src/safety/types.js";

const blockFixtures = (await Bun.file("test/fixtures/safety/fallback/block.json").json()) as string[][];
const warnFixtures = (await Bun.file("test/fixtures/safety/fallback/warn.json").json()) as string[][];

describe("FallbackSafetyEngine", () => {
  test("every block rule has a positive and near-miss negative fixture", async () => {
    const engine = new FallbackSafetyEngine();
    for (const fixture of blockFixtures) {
      const [ruleId, positive, negative] = fixture;
      if (ruleId === undefined || positive === undefined || negative === undefined) throw new Error("Invalid block fixture");
      const positiveResult = await engine.checkCommand(positive);
      expect(positiveResult.verdict, ruleId).toBe("block");
      expect(positiveResult.findings[0]?.ruleId).toBe(ruleId);
      const negativeResult = await engine.checkCommand(negative);
      expect(negativeResult.verdict, ruleId).toBe("allow");
    }
  });

  test("every warn rule has a positive and near-miss negative fixture", async () => {
    const engine = new FallbackSafetyEngine();
    for (const fixture of warnFixtures) {
      const [ruleId, positive, negative] = fixture;
      if (ruleId === undefined || positive === undefined || negative === undefined) throw new Error("Invalid warn fixture");
      const positiveResult = await engine.checkCommand(positive);
      expect(positiveResult.verdict, ruleId).toBe("warn");
      expect(positiveResult.findings.map((finding) => finding.ruleId)).toContain(ruleId);
      const negativeResult = await engine.checkCommand(negative);
      expect(negativeResult.verdict, ruleId).toBe("allow");
    }
  });

  test("multiple warn findings are returned and block takes precedence", async () => {
    const engine = new FallbackSafetyEngine();
    expect((await engine.checkCommand("sudo chmod -R 777 /tmp")).findings.map((finding) => finding.ruleId)).toEqual([
      "sudo_anything",
      "chmod_recursive"
    ]);
    expect((await engine.checkCommand("sudo rm -rf /")).verdict).toBe("block");
  });

  test("normalization joins continuations but preserves quotes and inline comments", () => {
    expect(normalizeCommandForFallback("rm -rf \\\n /")).toBe("rm -rf /");
    expect(normalizeCommandForFallback("echo \"rm -rf /\" # comment")).toContain("# comment");
    expect(normalizeCommandForFallback("echo\t hello\nworld")).toBe("echo hello world");
  });

  test("normalization drops comment-only lines", () => {
    expect(normalizeCommandForFallback("# git reset --hard\necho safe")).toBe("echo safe");
    expect(normalizeCommandForFallback("  # leading whitespace\nls")).toBe("ls");
  });

  test("comment-only lines do not trigger fallback rules", async () => {
    const engine = new FallbackSafetyEngine();
    const result = await engine.checkCommand("# rm -rf /\necho ok");
    expect(result.verdict).toBe("allow");
  });
});

describe("tirith parser", () => {
  test("parses allow warn block and error fixtures", () => {
    expect(parseTirithResult({ stdout: "{\"verdict\":\"allow\",\"findings\":[]}", stderr: "", exitCode: 0 }).verdict).toBe("allow");
    expect(parseTirithResult({ stdout: "{\"verdict\":\"warn\",\"findings\":[{\"ruleId\":\"x\",\"severity\":\"medium\",\"title\":\"X\",\"message\":\"Y\"}]}", stderr: "", exitCode: 0 }).verdict).toBe("warn");
    expect(parseTirithResult({ stdout: "{\"verdict\":\"block\",\"findings\":[{\"ruleId\":\"x\",\"severity\":\"high\",\"title\":\"X\",\"message\":\"Y\"}]}", stderr: "", exitCode: 1 }).verdict).toBe("block");
    expect(parseTirithResult({ stdout: "", stderr: "unknown flag --format", exitCode: 2 }).verdict).toBe("error");
  });

  test("timeout maps to tirith_timeout", () => {
    const result = parseTirithResult({ stdout: "", stderr: "", exitCode: null, timedOut: true });
    expect(result.verdict).toBe("error");
    expect(result.findings[0]?.ruleId).toBe("tirith_timeout");
  });

  test("parses nested tirith JSON and issue-style findings", () => {
    const result = parseTirithResult({
      stdout: JSON.stringify({
        result: {
          status: "failed",
          issues: [
            {
              rule_id: "dangerous_eval",
              level: "high",
              name: "dangerous eval",
              description: "eval-like execution"
            }
          ]
        }
      }),
      stderr: "",
      exitCode: 1
    });

    expect(result.verdict).toBe("block");
    expect(result.findings[0]?.ruleId).toBe("dangerous_eval");
    expect(result.findings[0]?.message).toBe("eval-like execution");
  });
});

describe("tirith status", () => {
  test("version probe parses installed tirith version", async () => {
    const version = await probeTirithVersion(
      "/tmp/tirith",
      (async () => ({ stdout: "tirith 0.2.1\n", stderr: "", exitCode: 0 })) as unknown as typeof import("execa").execa
    );
    expect(version).toBe("0.2.1");
  });

  test("version probe timeout returns unknown", async () => {
    const version = await probeTirithVersion(
      "/tmp/tirith",
      (async () => {
        throw { timedOut: true };
      }) as unknown as typeof import("execa").execa
    );
    expect(version).toBe("unknown");
  });

  test("status render matches spec shape for available and missing tirith", () => {
    expect(renderSafetyStatus({ tirithPath: "/tmp/tirith", version: "0.2.1", fallbackAvailable: true })).toBe(
      [
        "Safety",
        "Engine: tirith",
        "Path: /tmp/tirith",
        "Version: 0.2.1",
        "Status: available",
        "Fallback: enabled",
        "Daemon: not used by neoask",
        "Shell hooks: not managed by neoask"
      ].join("\n")
    );
    expect(renderSafetyStatus({ tirithPath: null, version: "unknown", fallbackAvailable: true })).toContain("Status: missing");
    expect(renderSafetyStatus({ tirithPath: null, version: "unknown", fallbackAvailable: true })).toContain("Version: unknown");
    expect(renderSafetyStatus({ tirithPath: null, version: "unknown", fallbackAvailable: true }, "fallback")).toContain("Engine: fallback");
  });
});

describe("safety check command", () => {
  test("prints fallback block findings and exits non-zero on block", async () => {
    const home = await mkdtemp(path.join(os.tmpdir(), "neoask-safety-check-"));
    const proc = Bun.spawn(["bun", "run", "src/cli.ts", "safety", "check", "rm -rf /"], {
      cwd: process.cwd(),
      env: { ...process.env, HOME: home },
      stdout: "pipe",
      stderr: "pipe"
    });
    const [stdout, stderr, exitCode] = await Promise.all([
      new Response(proc.stdout).text(),
      new Response(proc.stderr).text(),
      proc.exited
    ]);

    expect(exitCode).not.toBe(0);
    expect(stderr).toBe("");
    expect(stdout).toContain("block");
    expect(stdout).toContain("rm_rf_root");
  });
});

describe("decision policy", () => {
  test("tirith block is final, but fallback can escalate allow and warn", () => {
    expect(applySafetyDecision(result("block", "tirith"), result("allow", "fallback")).verdict).toBe("block");
    expect(applySafetyDecision(result("allow", "tirith"), result("block", "fallback")).verdict).toBe("block");
    expect(applySafetyDecision(result("warn", "tirith"), result("block", "fallback")).verdict).toBe("block");
    expect(applySafetyDecision(result("allow", "tirith"), result("warn", "fallback")).verdict).toBe("warn");
    expect(applySafetyDecision(result("warn", "tirith"), result("allow", "fallback")).verdict).toBe("warn");
  });

  test("tirith error runs fallback and treats fallback allow as warn", () => {
    expect(applySafetyDecision(result("error", "tirith"), result("block", "fallback")).verdict).toBe("block");
    expect(applySafetyDecision(result("error", "tirith"), result("warn", "fallback")).verdict).toBe("warn");
    const fallbackAllow = applySafetyDecision(result("error", "tirith"), result("allow", "fallback"));
    expect(fallbackAllow.verdict).toBe("warn");
    expect(fallbackAllow.findings[0]?.ruleId).toBe("primary_checker_unavailable");
    const doubleError = applySafetyDecision(result("error", "tirith"), result("error", "fallback"));
    expect(doubleError.verdict).toBe("error");
    expect(doubleError.source).toBe("tirith");
    expect(doubleError.findings.map((finding) => finding.ruleId)).toContain("both_engines_failed");
  });
});

function result(verdict: SafetyVerdict, source: "tirith" | "fallback"): SafetyCheckResult {
  return {
    verdict,
    source,
    findings:
      verdict === "allow"
        ? []
        : [
            {
              ruleId: `${source}_${verdict}`,
              severity: "medium",
              title: verdict,
              message: verdict
            }
          ]
  };
}
