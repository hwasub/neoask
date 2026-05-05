import type { ReactElement, ReactNode } from "react";
import { Box, Text } from "ink";
import { VERSION } from "../../commands/version.js";
import type { CommandPlaceholder } from "../../llm/schema.js";
import type { SafetyCheckResult, SafetyFinding, SafetyVerdict } from "../../safety/types.js";
import type { FollowUpNote } from "../followUp.js";

export function CommandText(props: { command: string }): ReactElement {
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

export function SuggestionList(props: { title: string; items: Array<{ command: string; reason?: string; label?: string }> }): ReactElement {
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

export function PlaceholderList(props: { placeholders: CommandPlaceholder[] }): ReactElement {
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

export function FollowUpNotes(props: { notes: FollowUpNote[] }): ReactElement {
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

export function SafetyPanel(props: { safety?: SafetyCheckResult | undefined }): ReactElement {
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

export function Frame(props: { width: number; children: ReactNode }): ReactElement {
  const width = Math.max(60, Math.min(props.width - 2, 120));
  return (
    <Box width={width} flexDirection="column" borderStyle="single" borderColor="gray" paddingX={1} paddingY={0}>
      {props.children}
    </Box>
  );
}

export function Header(): ReactElement {
  return (
    <Box>
      <Text color="cyan" bold>
        neoask
      </Text>
      <Text color="gray"> v{VERSION}</Text>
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
