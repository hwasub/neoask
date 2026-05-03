import { z } from "zod";

export const CommandPlaceholderSchema = z
  .object({
    name: z.string().regex(/^[A-Z][A-Z0-9_]*$/),
    prompt: z.string().min(1),
    description: z.string().nullable().default(null),
    defaultValue: z.string().nullable().default(null)
  })
  .strict();

export const ClarificationOptionSchema = z
  .object({
    label: z.string().min(1),
    value: z.string().min(1),
    description: z.string().nullable().default(null)
  })
  .strict();

export const CommandProposalSchema = z
  .object({
    intent: z.string().min(1),
    command: z.string().min(1),
    executionMode: z.enum(["argv", "shell"]),
    argv: z
      .object({
        program: z.string().min(1),
        args: z.array(z.string())
      })
      .strict()
      .nullable(),
    cwdRequired: z.boolean(),
    explanation: z.string().min(1),
    placeholders: z.array(CommandPlaceholderSchema).max(8).default([]),
    alternatives: z.array(
      z
        .object({
          label: z.string().min(1),
          command: z.string().min(1)
        })
        .strict()
    ).max(3).default([]),
    requiresClarification: z.boolean(),
    clarificationQuestion: z.string().nullable(),
    clarificationOptions: z.array(ClarificationOptionSchema).max(4).default([])
  })
  .strict();

export const AnswerResponseSchema = z
  .object({
    intent: z.string().min(1),
    answer: z.string().min(1),
    inputSummary: z.string().nullable(),
    citations: z.array(z.string()).default([]),
    warnings: z.array(z.string()).default([]),
    requiresClarification: z.boolean(),
    clarificationQuestion: z.string().nullable(),
    clarificationOptions: z.array(ClarificationOptionSchema).max(4).default([])
  })
  .strict();

export const CommandLLMResponseSchema = CommandProposalSchema.extend({
  kind: z.literal("command")
});

export const AnswerLLMResponseSchema = AnswerResponseSchema.extend({
  kind: z.literal("answer")
});

export const LLMResponseSchema = z.discriminatedUnion("kind", [
  CommandLLMResponseSchema,
  AnswerLLMResponseSchema
]);

export const ContinuationPayloadSchema = z.union([CommandProposalSchema, AnswerResponseSchema]);

export type CommandPlaceholder = z.infer<typeof CommandPlaceholderSchema>;
export type ClarificationOption = z.infer<typeof ClarificationOptionSchema>;
export type CommandProposal = z.infer<typeof CommandProposalSchema>;
export type AnswerResponse = z.infer<typeof AnswerResponseSchema>;
export type CommandLLMResponse = z.infer<typeof CommandLLMResponseSchema>;
export type AnswerLLMResponse = z.infer<typeof AnswerLLMResponseSchema>;
export type LLMResponse = z.infer<typeof LLMResponseSchema>;
export type ContinuationPayload = z.infer<typeof ContinuationPayloadSchema>;

export function parseLLMResponsePayload(payload: unknown): LLMResponse {
  const command = CommandProposalSchema.safeParse(payload);
  if (command.success) return { kind: "command", ...command.data };

  const answer = AnswerResponseSchema.safeParse(payload);
  if (answer.success) return { kind: "answer", ...answer.data };

  return LLMResponseSchema.parse(payload);
}
