import { z } from "zod";

export const SafetySeveritySchema = z.enum(["info", "low", "medium", "high", "critical"]);
export const SafetyVerdictSchema = z.enum(["allow", "warn", "block", "error"]);

export const SafetyFindingSchema = z
  .object({
    ruleId: z.string().min(1),
    severity: SafetySeveritySchema,
    title: z.string().min(1),
    message: z.string().min(1),
    remediation: z.string().optional()
  })
  .strict();

export const SafetyCheckResultSchema = z
  .object({
    verdict: SafetyVerdictSchema,
    findings: z.array(SafetyFindingSchema),
    source: z.enum(["tirith", "fallback"]),
    raw: z.unknown().optional(),
    fallbackUsed: z.boolean().optional(),
    primaryError: z.unknown().optional(),
    suggestion: z.string().optional()
  })
  .strict();

export type SafetyVerdict = z.infer<typeof SafetyVerdictSchema>;
export type SafetySeverity = z.infer<typeof SafetySeveritySchema>;
export type SafetyFinding = z.infer<typeof SafetyFindingSchema>;
export type SafetyCheckResult = z.infer<typeof SafetyCheckResultSchema>;

export interface SafetyEngine {
  readonly name: string;
  isAvailable(): Promise<boolean>;
  checkCommand(command: string): Promise<SafetyCheckResult>;
}
