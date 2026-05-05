import { useMemo, useState, type ReactElement, type ReactNode } from "react";
import { Box, Text, render, useInput } from "ink";
import TextInput from "ink-text-input";
import { UserCancelledError } from "../../utils/errors.js";
import { Frame, Header } from "./layout.js";
import { renderOptions, streamColumns, type InputStream, type OutputStream } from "./types.js";

export interface ChoicePromptProps<T> {
  title: string;
  choices: T[];
  renderChoice: (choice: T) => string;
  header?: ReactNode;
  output: OutputStream;
  input?: InputStream | undefined;
  cancelValue?: T | undefined;
  hotkeyFor?: ((choice: T, index: number) => string | undefined) | undefined;
}

export function promptForRichChoice<T>(props: ChoicePromptProps<T>): Promise<T> {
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

export interface InputPromptProps {
  title: string;
  description?: string | undefined;
  initialValue: string;
  submitLabel: string;
  output: OutputStream;
  input?: InputStream | undefined;
  header?: ReactNode;
}

export function promptForRichInput(props: InputPromptProps): Promise<string> {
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

function normalizeHotkey(value: string | undefined): string | undefined {
  const trimmed = value?.trim().toLowerCase();
  return trimmed === undefined || trimmed.length === 0 ? undefined : trimmed.slice(0, 1);
}
