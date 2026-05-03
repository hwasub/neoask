import type { Writable } from "node:stream";
import { useEffect, useMemo, useState, type ReactElement, type ReactNode } from "react";
import { Box, Text, render, useInput } from "ink";
import type { UIConfig } from "../../core/config.js";
import type { CommandProposal } from "../../llm/schema.js";
import type { StdinContext } from "../../llm/types.js";
import type { SafetyCheckResult, SafetyFinding, SafetyVerdict } from "../../safety/types.js";
import type { FollowUpNote } from "../followUp.js";
import { formatBytes } from "../formatting.js";
import {
  getDecisionChoices,
  promptForDecision,
  promptForEditedCommand,
  promptForFollowUp,
  type Decision,
  type DecisionChoice
} from "../prompts.js";
import { UserCancelledError } from "../../utils/errors.js";

type OutputStream = Writable & { isTTY?: boolean; columns?: number };
type InputStream = NodeJS.ReadStream & { isTTY?: boolean };

export interface RichPromptOptions {
  request: string;
  stdin?: StdinContext | undefined;
  output: OutputStream;
  input?: InputStream | undefined;
  ui: UIConfig;
}

export interface RichProposalState {
  proposal: CommandProposal;
  safety: SafetyCheckResult;
  followUpNotes?: FollowUpNote[];
}

export async function withRichStatus<T>(
  label: string,
  task: () => Promise<T>,
  options: RichPromptOptions,
  screen?: RichProposalState
): Promise<T> {
  let instance: ReturnType<typeof render> | undefined;
  try {
    instance = render(
      <LoadingScreen label={label} request={options.request} stdin={options.stdin} width={streamColumns(options.output)} screen={screen} />,
      renderOptions(options)
    );
  } catch {
    return task();
  }

  try {
    return await task();
  } finally {
    instance.unmount();
  }
}

export async function promptForRichDecision(
  safety: SafetyCheckResult,
  allowExecutionOnSafetyError: boolean,
  proposal: CommandProposal,
  options: RichPromptOptions,
  followUpNotes: FollowUpNote[] = []
): Promise<Decision> {
  try {
    const choices = getDecisionChoices(safety, allowExecutionOnSafetyError, proposal);
    const cancelChoice = choices.find((choice) => choice.value === "cancel") ?? choices[0];
    const choice = await promptForRichChoice<DecisionChoice>({
      title: "Run this command?",
      choices,
      renderChoice: (item) => item.name,
      header: (
        <ProposalScreen
          request={options.request}
          proposal={proposal}
          safety={safety}
          stdin={options.stdin}
          width={streamColumns(options.output)}
          followUpNotes={followUpNotes}
        />
      ),
      output: options.output,
      input: options.input,
      cancelValue: cancelChoice,
      hotkeyFor: (item) => decisionHotkey(item.value)
    });

    if (choice.value === "run_alternative") {
      return {
        type: choice.value,
        index: await promptForSuggestedCommand("Alternative command", proposal.alternatives, options)
      };
    }

    return { type: choice.value };
  } catch (error) {
    if (error instanceof UserCancelledError) return { type: "cancel" };
    return promptForDecision(safety, allowExecutionOnSafetyError, proposal);
  }
}

export async function promptForRichEditedCommand(command: string, options: RichPromptOptions): Promise<string> {
  try {
    return await promptForRichInput({
      title: "Edit command",
      initialValue: command,
      submitLabel: "Submit for safety check",
      output: options.output,
      input: options.input
    });
  } catch (error) {
    if (error instanceof UserCancelledError) throw error;
    return promptForEditedCommand(command);
  }
}

export async function promptForRichFollowUp(
  options: RichPromptOptions,
  screen?: RichProposalState
): Promise<string> {
  try {
    return await promptForRichInput({
      title: "Follow-up",
      initialValue: "",
      submitLabel: "Ask model",
      output: options.output,
      input: options.input,
      header:
        screen === undefined ? undefined : (
          <ProposalScreen
            request={options.request}
            proposal={screen.proposal}
            safety={screen.safety}
            stdin={options.stdin}
            width={streamColumns(options.output)}
            followUpNotes={screen.followUpNotes ?? []}
          />
        )
    });
  } catch (error) {
    if (error instanceof UserCancelledError) throw error;
    return promptForFollowUp();
  }
}

async function promptForSuggestedCommand(
  title: string,
  commands: Array<{ command: string; reason?: string; label?: string }>,
  options: RichPromptOptions
): Promise<number> {
  if (commands.length <= 1) return 0;
  const selected = await promptForRichChoice({
    title,
    choices: commands.map((command, index) => ({ ...command, index })),
    renderChoice: (item) => `${item.index + 1}. ${item.label ?? item.reason ?? item.command}`,
    output: options.output,
    input: options.input,
    cancelValue: { ...commands[0], index: 0 },
    hotkeyFor: (_item, index) => String(index + 1)
  });
  return selected.index;
}

interface ChoicePromptProps<T> {
  title: string;
  choices: T[];
  renderChoice: (choice: T) => string;
  header?: ReactNode;
  output: OutputStream;
  input?: InputStream | undefined;
  cancelValue?: T | undefined;
  hotkeyFor?: ((choice: T, index: number) => string | undefined) | undefined;
}

function promptForRichChoice<T>(props: ChoicePromptProps<T>): Promise<T> {
  return new Promise<T>((resolve) => {
    let instance: ReturnType<typeof render> | undefined;
    const finish = (value: T): void => {
      instance?.unmount();
      resolve(value);
    };

    instance = render(
      <ChoicePrompt
        title={props.title}
        choices={props.choices}
        renderChoice={props.renderChoice}
        header={props.header}
        cancelValue={props.cancelValue}
        hotkeyFor={props.hotkeyFor}
        onSubmit={finish}
      />,
      renderOptions(props)
    );
  });
}

interface InputPromptProps {
  title: string;
  initialValue: string;
  submitLabel: string;
  output: OutputStream;
  input?: InputStream | undefined;
  header?: ReactNode;
}

function promptForRichInput(props: InputPromptProps): Promise<string> {
  return new Promise<string>((resolve, reject) => {
    let instance: ReturnType<typeof render> | undefined;
    const finish = (value: string): void => {
      instance?.unmount();
      resolve(value);
    };
    const cancel = (): void => {
      instance?.unmount();
      reject(new UserCancelledError());
    };

    instance = render(
      <TextInputPrompt
        title={props.title}
        initialValue={props.initialValue}
        submitLabel={props.submitLabel}
        header={props.header}
        onSubmit={finish}
        onCancel={cancel}
      />,
      renderOptions(props)
    );
  });
}

function LoadingScreen(props: {
  label: string;
  request: string;
  stdin?: StdinContext | undefined;
  width: number;
  screen?: RichProposalState | undefined;
}): ReactElement {
  const [frame, setFrame] = useState(0);
  useEffect(() => {
    const timer = setInterval(() => setFrame((value) => value + 1), 80);
    return () => clearInterval(timer);
  }, []);

  const frames = ["-", "\\", "|", "/"] as const;
  if (props.screen !== undefined) {
    return (
      <Box flexDirection="column">
        <ProposalScreen
          request={props.request}
          proposal={props.screen.proposal}
          safety={props.screen.safety}
          stdin={props.stdin}
          width={props.width}
          followUpNotes={props.screen.followUpNotes ?? []}
        />
        <Box marginTop={1}>
          <Text color="cyan">{frames[frame % frames.length]} </Text>
          <Text>{props.label}...</Text>
        </Box>
      </Box>
    );
  }

  return (
    <Frame width={props.width}>
      <Header />
      <Text color="gray">ask "{props.request}"</Text>
      {props.stdin?.present === true ? <Text color="gray">stdin {formatBytes(props.stdin.bytes)} received</Text> : null}
      <Box marginTop={1}>
        <Text color="cyan">{frames[frame % frames.length]} </Text>
        <Text>{props.label}...</Text>
      </Box>
    </Frame>
  );
}

function ProposalScreen(props: {
  request: string;
  proposal: CommandProposal;
  safety: SafetyCheckResult;
  stdin?: StdinContext | undefined;
  width: number;
  followUpNotes?: FollowUpNote[] | undefined;
}): ReactElement {
  const wide = props.width >= 96;
  return (
    <Frame width={props.width}>
      <Header />
      <Text color="gray">ask "{props.request}"</Text>
      {props.stdin?.present === true ? <Text color="gray">stdin {formatBytes(props.stdin.bytes)} received</Text> : null}
      <Box marginTop={1} flexDirection={wide ? "row" : "column"} gap={1}>
        <Box flexDirection="column" flexGrow={1} borderStyle="single" borderColor="gray" paddingX={1} paddingY={0}>
          <Text color="white" bold>
            Proposed command
          </Text>
          <Box marginY={1} borderStyle="single" borderColor="gray" paddingX={1}>
            <Text color="green">{props.proposal.command}</Text>
          </Box>
          <Text color="white" bold>
            Explanation
          </Text>
          <Text>{props.proposal.explanation}</Text>
          {props.followUpNotes !== undefined && props.followUpNotes.length > 0 ? <FollowUpNotes notes={props.followUpNotes} /> : null}
          {props.proposal.alternatives.length > 0 ? <SuggestionList title="Alternatives" items={props.proposal.alternatives} /> : null}
        </Box>
        <SafetyPanel safety={props.safety} />
      </Box>
    </Frame>
  );
}

function ChoicePrompt<T>(props: {
  title: string;
  choices: T[];
  renderChoice: (choice: T) => string;
  header?: ReactNode;
  cancelValue?: T | undefined;
  hotkeyFor?: ((choice: T, index: number) => string | undefined) | undefined;
  onSubmit: (choice: T) => void;
}): ReactElement {
  const [selected, setSelected] = useState(0);
  const choices = props.choices;
  const hotkeys = useMemo(() => choices.map((choice, index) => normalizeHotkey(props.hotkeyFor?.(choice, index))), [choices, props.hotkeyFor]);
  useInput((input, key) => {
    if (key.leftArrow || key.upArrow || (key.shift && key.tab)) {
      setSelected((value) => (value - 1 + choices.length) % choices.length);
      return;
    }
    if (key.rightArrow || key.downArrow || key.tab) {
      setSelected((value) => (value + 1) % choices.length);
      return;
    }
    if (key.return) {
      const choice = choices[selected];
      if (choice !== undefined) props.onSubmit(choice);
      return;
    }
    const hotkeyIndex = input.length === 1 ? hotkeys.indexOf(input.toLowerCase()) : -1;
    if (hotkeyIndex >= 0) {
      const choice = choices[hotkeyIndex];
      if (choice !== undefined) props.onSubmit(choice);
      return;
    }
    if ((key.ctrl && input === "c") || key.escape) {
      const choice = props.cancelValue ?? choices[0];
      if (choice !== undefined) props.onSubmit(choice);
    }
  });

  return (
    <Box flexDirection="column">
      {props.header}
      <Box marginTop={1}>
        <Text color="green">{props.title}</Text>
      </Box>
      <ActionList choices={choices} selected={selected} renderChoice={props.renderChoice} hotkeys={hotkeys} />
      <Text color="gray">Enter: select  Up/Down/Tab: move  Hotkey: jump  Esc/Ctrl+C: cancel</Text>
    </Box>
  );
}

function TextInputPrompt(props: {
  title: string;
  initialValue: string;
  submitLabel: string;
  header?: ReactNode;
  onSubmit: (value: string) => void;
  onCancel: () => void;
}): ReactElement {
  const [value, setValue] = useState(props.initialValue);
  useInput((input, key) => {
    if ((key.ctrl && input === "c") || key.escape) {
      props.onCancel();
      return;
    }
    if (key.return && value.trim().length > 0) {
      props.onSubmit(value);
      return;
    }
    if (key.backspace || key.delete) {
      setValue((current) => current.slice(0, -1));
      return;
    }
    if (!key.ctrl && !key.meta && input.length > 0) {
      setValue((current) => `${current}${input}`);
    }
  });

  return (
    <Box flexDirection="column">
      {props.header ?? (
        <Frame width={streamColumns(process.stdout as OutputStream)}>
          <Header />
        </Frame>
      )}
      <Text color="cyan" bold>
        {props.title}
      </Text>
      <Box marginTop={1} borderStyle="single" borderColor="gray" paddingX={1}>
        <Text color="green">{value}</Text>
        <Text color="cyan">_</Text>
      </Box>
      <Box marginTop={1}>
        <Text color="green">{props.submitLabel} (Enter)</Text>
        <Text color="gray">  Ctrl+C: cancel</Text>
      </Box>
    </Box>
  );
}

function ActionList<T>(props: { choices: T[]; selected: number; renderChoice: (choice: T) => string; hotkeys: Array<string | undefined> }): ReactElement {
  return (
    <Box marginY={1} flexDirection="column">
      {props.choices.map((choice, index) => (
        <Box key={`${index}:${props.renderChoice(choice)}`}>
          <Text color={index === props.selected ? "green" : "white"}>
            {index === props.selected ? "> " : "  "}
            {props.hotkeys[index] !== undefined ? <Text color="cyan">[{props.hotkeys[index]}] </Text> : null}
            {props.renderChoice(choice)}
          </Text>
        </Box>
      ))}
    </Box>
  );
}

function decisionHotkey(type: DecisionChoice["value"]): string {
  if (type === "run") return "r";
  if (type === "run_alternative") return "a";
  if (type === "edit") return "e";
  if (type === "follow_up") return "f";
  if (type === "safer_alternative") return "s";
  if (type === "retry_safety") return "t";
  return "q";
}

function normalizeHotkey(value: string | undefined): string | undefined {
  const trimmed = value?.trim().toLowerCase();
  return trimmed === undefined || trimmed.length === 0 ? undefined : trimmed.slice(0, 1);
}

function SuggestionList(props: { title: string; items: Array<{ command: string; reason?: string; label?: string }> }): ReactElement {
  return (
    <Box marginTop={1} flexDirection="column">
      <Text color="cyan">{props.title}</Text>
      {props.items.map((item, index) => (
        <Box key={`${props.title}:${index}`} flexDirection="column">
          <Text>
            {index + 1}. <Text color="green">{item.command}</Text>
          </Text>
          {item.label !== undefined ? <Text color="gray">   {item.label}</Text> : null}
          {item.reason !== undefined ? <Text color="gray">   {item.reason}</Text> : null}
        </Box>
      ))}
    </Box>
  );
}

function FollowUpNotes(props: { notes: FollowUpNote[] }): ReactElement {
  return (
    <Box marginTop={1} flexDirection="column">
      <Text color="cyan">Follow-up answers</Text>
      {props.notes.map((note, index) => (
        <Box key={`${index}:${note.question}`} flexDirection="column">
          <Text>
            <Text color="cyan">Q </Text>
            {note.question}
          </Text>
          <Text>
            <Text color="cyan">A </Text>
            {note.answer}
          </Text>
        </Box>
      ))}
    </Box>
  );
}

function SafetyPanel(props: { safety: SafetyCheckResult }): ReactElement {
  return (
    <Box width={34} flexDirection="column" borderStyle="single" borderColor="gray" paddingX={1}>
      <Text color="cyan" bold>
        Safety
      </Text>
      <Text>
        Result <Verdict verdict={props.safety.verdict} />
      </Text>
      <Text>{props.safety.findings.length === 0 ? "No issues detected" : `${props.safety.findings.length} finding(s)`}</Text>
      {props.safety.findings.map((finding) => (
        <Finding key={`${finding.ruleId}:${finding.title}`} finding={finding} />
      ))}
      <Box marginTop={1}>
        <Text color="cyan">Source</Text>
      </Box>
      <Text>{props.safety.source}</Text>
      {props.safety.fallbackUsed === true ? <Text color="yellow">fallback used</Text> : null}
      {props.safety.verdict === "block" ? <Text color="red">This command cannot be run.</Text> : null}
    </Box>
  );
}

function Finding(props: { finding: SafetyFinding }): ReactElement {
  return (
    <Box flexDirection="column" marginTop={1}>
      <Text color={props.finding.severity === "high" ? "red" : props.finding.severity === "medium" ? "yellow" : "gray"}>
        {props.finding.ruleId}
      </Text>
      <Text color="gray">{props.finding.message}</Text>
    </Box>
  );
}

function Verdict(props: { verdict: SafetyVerdict }): ReactElement {
  const color = props.verdict === "allow" ? "green" : props.verdict === "warn" ? "yellow" : "red";
  return <Text color={color}>{props.verdict}</Text>;
}

function Frame(props: { width: number; children: ReactNode }): ReactElement {
  const width = Math.max(60, Math.min(props.width - 2, 120));
  return (
    <Box width={width} flexDirection="column" borderStyle="single" borderColor="gray" paddingX={1} paddingY={0}>
      {props.children}
    </Box>
  );
}

function Header(): ReactElement {
  return (
    <Box>
      <Text color="cyan" bold>
        neoask
      </Text>
      <Text color="gray"> v0.5.0</Text>
    </Box>
  );
}

function renderOptions(options: { output: OutputStream; input?: InputStream | undefined }): Parameters<typeof render>[1] {
  return {
    stdout: options.output as NodeJS.WriteStream,
    stderr: options.output as NodeJS.WriteStream,
    stdin: options.input ?? process.stdin,
    exitOnCtrlC: false
  };
}

function streamColumns(stream: OutputStream): number {
  return stream.columns ?? process.stdout.columns ?? 100;
}
