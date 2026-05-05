import { useEffect, useState, type ReactElement } from "react";
import { Box, Text } from "ink";
import type { CommandProposal } from "../../llm/schema.js";
import type { StdinContext } from "../../llm/types.js";
import type { SafetyCheckResult } from "../../safety/types.js";
import type { FollowUpNote } from "../followUp.js";
import { formatBytes } from "../formatting.js";
import { placeholdersForCommand } from "../../utils/shell.js";
import type { RichProposalState } from "./types.js";
import { FollowUpNotes, Frame, Header, PlaceholderList, SafetyPanel, SuggestionList, CommandText } from "./layout.js";

export function LoadingScreen(props: {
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

export function ProposalScreen(props: {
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
