import { describe, expect, test } from "bun:test";
import { FallbackSafetyEngine } from "../../src/safety/fallback.js";
import { normalizeCommandForFallback } from "../../src/safety/normalize.js";
import { applySafetyDecision } from "../../src/safety/registry.js";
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

  test("normalization joins continuations but preserves quotes and comments", () => {
    expect(normalizeCommandForFallback("rm -rf \\\n /")).toBe("rm -rf /");
    expect(normalizeCommandForFallback("echo \"rm -rf /\" # comment")).toContain("# comment");
    expect(normalizeCommandForFallback("echo\t hello\nworld")).toBe("echo hello world");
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
});

describe("decision policy", () => {
  test("tirith allow warn block are final", () => {
    for (const verdict of ["allow", "warn", "block"] as const) {
      expect(applySafetyDecision(result(verdict, "tirith"), result("block", "fallback")).verdict).toBe(verdict);
    }
  });

  test("tirith error runs fallback and treats fallback allow as warn", () => {
    expect(applySafetyDecision(result("error", "tirith"), result("block", "fallback")).verdict).toBe("block");
    expect(applySafetyDecision(result("error", "tirith"), result("warn", "fallback")).verdict).toBe("warn");
    const fallbackAllow = applySafetyDecision(result("error", "tirith"), result("allow", "fallback"));
    expect(fallbackAllow.verdict).toBe("warn");
    expect(fallbackAllow.findings[0]?.ruleId).toBe("primary_checker_unavailable");
    expect(applySafetyDecision(result("error", "tirith"), result("error", "fallback")).verdict).toBe("error");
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
