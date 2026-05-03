import type { Writable } from "node:stream";
import { useEffect, useMemo, useState, type ReactElement, type ReactNode } from "react";
import { Box, Text, render, useInput } from "ink";
import TextInput from "ink-text-input";
import { VERSION } from "../../commands/version.js";
import type { UIConfig } from "../../core/config.js";
import type { ClarificationOption, CommandPlaceholder, CommandProposal } from "../../llm/schema.js";
import type { StdinContext } from "../../llm/types.js";
import type { SafetyCheckResult, SafetyFinding, SafetyVerdict } from "../../safety/types.js";
import type { FollowUpNote } from "../followUp.js";
import { formatBytes } from "../formatting.js";
import {
  getDecisionChoices,
  getPlaceholderDecisionChoices,
  promptForClarification,
  promptForDecision,
  promptForEditedCommand,
  promptForFollowUp,
  promptForPlaceholderDecision,
  promptForPlaceholderValues,
  type Decision,
  type DecisionChoice
} from "../prompts.js";
import { UserCancelledError } from "../../utils/errors.js";
import { placeholdersForCommand } from "../../utils/shell.js";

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
  safety?: SafetyCheckResult | undefined;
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

export async function promptForRichPlaceholderDecision(
  proposal: CommandProposal,
  options: RichPromptOptions,
  followUpNotes: FollowUpNote[] = []
): Promise<Decision> {
  try {
    const choices = getPlaceholderDecisionChoices(proposal);
    const cancelChoice = choices.find((choice) => choice.value === "cancel") ?? choices[0];
    const choice = await promptForRichChoice<DecisionChoice>({
      title: "Fill required values?",
      choices,
      renderChoice: (item) => item.name,
      header: (
        <ProposalScreen
          request={options.request}
          proposal={proposal}
          safety={undefined}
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
    return promptForPlaceholderDecision(proposal);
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

export async function promptForRichClarification(
  question: string,
  clarificationOptions: ClarificationOption[],
  options: RichPromptOptions,
  screen?: RichProposalState
): Promise<string> {
  try {
    if (clarificationOptions.length > 0) {
      const other = { label: "Other", value: "__neoask_other__", description: null, index: clarificationOptions.length };
      const selected = await promptForRichChoice({
        title: question,
        choices: [...clarificationOptions.map((option, index) => ({ ...option, index })), other],
        renderChoice: (item) => `${item.index + 1}. ${item.label}${item.description === null ? "" : ` - ${item.description}`}`,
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
          ),
        output: options.output,
        input: options.input,
        cancelValue: other,
        hotkeyFor: (_item, index) => String(index + 1)
      });
      if (selected.value !== other.value) return selected.value;
    }

    return await promptForRichInput({
      title: clarificationOptions.length > 0 ? "Other" : question,
      initialValue: "",
      submitLabel: "Continue",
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
    return promptForClarification(question, clarificationOptions);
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

export async function promptForRichPlaceholderValues(
  placeholders: CommandPlaceholder[],
  options: RichPromptOptions,
  screen: RichProposalState
): Promise<Record<string, string>> {
  if (placeholders.length === 0) return {};
  try {
    return await new Promise<Record<string, string>>((resolve, reject) => {
      let instance: ReturnType<typeof render> | undefined;
      const finish = (values: Record<string, string>): void => {
        instance?.unmount();
        resolve(values);
      };
      const cancel = (): void => {
        instance?.unmount();
        reject(new UserCancelledError());
      };
      instance = render(
        <PlaceholderForm
          placeholders={placeholders}
          header={
            <ProposalScreen
              request={options.request}
              proposal={screen.proposal}
              safety={screen.safety}
              stdin={options.stdin}
              width={streamColumns(options.output)}
              followUpNotes={screen.followUpNotes ?? []}
            />
          }
          onSubmit={finish}
          onCancel={cancel}
        />,
        renderOptions(options)
      );
    });
  } catch (error) {
    if (error instanceof UserCancelledError) throw error;
    return promptForPlaceholderValues(placeholders);
  }
}

function PlaceholderForm(props: {
  placeholders: CommandPlaceholder[];
  header: ReactNode;
  onSubmit: (values: Record<string, string>) => void;
  onCancel: () => void;
}): ReactElement {
  const [values, setValues] = useState<string[]>(() => props.placeholders.map((placeholder) => placeholder.defaultValue ?? ""));
  const [focused, setFocused] = useState(0);
  const [showError, setShowError] = useState(false);

  const advance = (): void => setFocused((current) => Math.min(current + 1, props.placeholders.length - 1));
  const retreat = (): void => setFocused((current) => Math.max(current - 1, 0));

  const trySubmit = (): void => {
    const missing = values.findIndex((value) => value.trim().length === 0);
    if (missing >= 0) {
      setFocused(missing);
      setShowError(true);
      return;
    }
    const result: Record<string, string> = {};
    props.placeholders.forEach((placeholder, index) => {
      result[placeholder.name] = values[index] ?? "";
    });
    props.onSubmit(result);
  };

  useInput((input, key) => {
    if ((key.ctrl && input === "c") || key.escape) {
      props.onCancel();
      return;
    }
    if (key.tab && key.shift) {
      retreat();
      return;
    }
    if (key.tab || key.downArrow) {
      advance();
      return;
    }
    if (key.upArrow) {
      retreat();
    }
  });

  const setValueAt = (index: number) => (next: string): void => {
    setValues((current) => current.map((value, position) => (position === index ? next : value)));
    if (showError) setShowError(false);
  };

  const handleSubmit = (): void => {
    if (focused < props.placeholders.length - 1) {
      advance();
      return;
    }
    trySubmit();
  };

  return (
    <Box flexDirection="column">
      {props.header}
      <Box marginTop={1} flexDirection="column">
        <Text color="cyan" bold>
          Fill in values
        </Text>
        {props.placeholders.map((placeholder, index) => {
          const isFocused = focused === index;
          const valueEmpty = (values[index] ?? "").trim().length === 0;
          const flagMissing = showError && valueEmpty;
          return (
            <Box key={placeholder.name} flexDirection="column" marginTop={1}>
              <Text>
                <Text color={isFocused ? "green" : "cyan"} bold>
                  {`<${placeholder.name}>`}
                </Text>
                {placeholder.description !== null ? <Text color="gray">  {placeholder.description}</Text> : null}
              </Text>
              <Box borderStyle="single" borderColor={flagMissing ? "red" : isFocused ? "green" : "gray"} paddingX={1}>
                <TextInput
                  value={values[index] ?? ""}
                  focus={isFocused}
                  onChange={setValueAt(index)}
                  onSubmit={handleSubmit}
                />
              </Box>
            </Box>
          );
        })}
        {showError ? (
          <Box marginTop={1}>
            <Text color="red">All values are required.</Text>
          </Box>
        ) : null}
        <Box marginTop={1}>
          <Text color="green">Enter: next/submit</Text>
          <Text color="gray">  Tab/Shift+Tab/Up/Down: move  Esc/Ctrl+C: cancel</Text>
        </Box>
      </Box>
    </Box>
  );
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
  return new Promise<T>((resolve, reject) => {
    if (props.choices.length === 0) {
      reject(new UserCancelledError("No choices available."));
      return;
    }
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
  description?: string | undefined;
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
        description={props.description}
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
  safety?: SafetyCheckResult | undefined;
  stdin?: StdinContext | undefined;
  width: number;
  followUpNotes?: FollowUpNote[] | undefined;
}): ReactElement {
  const wide = props.width >= 96;
  const placeholders = placeholdersForCommand(props.proposal);
  const showSafetyPanel = props.safety !== undefined || placeholders.length === 0;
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
            <CommandText command={props.proposal.command} />
          </Box>
          <Text color="white" bold>
            Explanation
          </Text>
          <Text>{props.proposal.explanation}</Text>
          {placeholders.length > 0 ? <PlaceholderList placeholders={placeholders} /> : null}
          {props.followUpNotes !== undefined && props.followUpNotes.length > 0 ? <FollowUpNotes notes={props.followUpNotes} /> : null}
          {props.proposal.alternatives.length > 0 ? <SuggestionList title="Alternatives" items={props.proposal.alternatives} /> : null}
        </Box>
        {showSafetyPanel ? <SafetyPanel safety={props.safety} /> : null}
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
  description?: string | undefined;
  initialValue: string;
  submitLabel: string;
  header?: ReactNode;
  onSubmit: (value: string) => void;
  onCancel: () => void;
}): ReactElement {
  const [value, setValue] = useState(props.initialValue);
  useInput((input, key) => {
    if ((key.ctrl && input === "c") || key.escape) props.onCancel();
  });
  const handleSubmit = (submitted: string): void => {
    if (submitted.trim().length === 0) return;
    props.onSubmit(submitted);
  };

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
      {props.description !== undefined ? <Text color="gray">{props.description}</Text> : null}
      <Box marginTop={1} borderStyle="single" borderColor="gray" paddingX={1}>
        <TextInput value={value} onChange={setValue} onSubmit={handleSubmit} />
      </Box>
      <Box marginTop={1}>
        <Text color="green">{props.submitLabel} (Enter)</Text>
        <Text color="gray">  Esc/Ctrl+C: cancel</Text>
      </Box>
    </Box>
  );
}

function CommandText(props: { command: string }): ReactElement {
  const parts: ReactNode[] = [];
  let lastIndex = 0;
  for (const match of props.command.matchAll(/<([A-Z][A-Z0-9_]*)>/g)) {
    if (match.index === undefined) continue;
    if (match.index > lastIndex) parts.push(props.command.slice(lastIndex, match.index));
    const token = match[0];
    parts.push(
      <Text key={`${match.index}:${token}`} color="cyan" bold>
        {token}
      </Text>
    );
    lastIndex = match.index + token.length;
  }
  if (lastIndex < props.command.length) parts.push(props.command.slice(lastIndex));
  return <Text color="green">{parts}</Text>;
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

function PlaceholderList(props: { placeholders: CommandPlaceholder[] }): ReactElement {
  return (
    <Box marginTop={1} flexDirection="column">
      <Text color="cyan">Values required</Text>
      {props.placeholders.map((placeholder) => (
        <Box key={placeholder.name} flexDirection="column">
          <Text>
            <Text color="cyan" bold>
              {`<${placeholder.name}>`}
            </Text>{" "}
            {placeholder.description ?? "Value required before safety check and execution."}
          </Text>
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

function SafetyPanel(props: { safety?: SafetyCheckResult | undefined }): ReactElement {
  if (props.safety === undefined) {
    return (
      <Box width={34} flexDirection="column" borderStyle="single" borderColor="gray" paddingX={1}>
        <Text color="cyan" bold>
          Safety
        </Text>
        <Text>
          Result <Text color="cyan">pending</Text>
        </Text>
        <Text>Fill required values before the safety check.</Text>
      </Box>
    );
  }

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
      <Text color="gray"> v{VERSION}</Text>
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
