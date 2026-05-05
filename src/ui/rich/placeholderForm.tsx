import { useState, type ReactElement, type ReactNode } from "react";
import { Box, Text, useInput } from "ink";
import TextInput from "ink-text-input";
import type { CommandPlaceholder } from "../../llm/schema.js";

export function PlaceholderForm(props: {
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
