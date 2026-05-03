import { z } from "zod";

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
    preflightCommands: z.array(
      z
        .object({
          command: z.string().min(1),
          reason: z.string().min(1)
        })
        .strict()
    ),
    alternatives: z.array(
      z
        .object({
          label: z.string().min(1),
          command: z.string().min(1)
        })
        .strict()
    ),
    requiresClarification: z.boolean(),
    clarificationQuestion: z.string().nullable()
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
    clarificationQuestion: z.string().nullable()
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
