import { Sparkles, ShieldAlert } from "lucide-react";
import type { AgentHarness, MessageItem } from "@/lib/types";
import { harnessNames } from "@/components/agent/actions";
import { ProviderIcon } from "@/components/provider-icon";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Bubble, BubbleContent } from "@/components/ui/bubble";
import { CopyButton } from "@/components/ui/copy-button";
import { Message, MessageAvatar, MessageContent, MessageHeader } from "@/components/ui/message";
import { useT } from "@/lib/i18n";
import { formatClockTime } from "@/lib/utils";
import { extractContent, type ToolResultInfo } from "./content-extract";
import { FoldedContent, MESSAGE_FOLD_LINES } from "./folded-content";
import { MultimodalParts } from "./multimodal-parts";
import { Reasoning } from "./reasoning";
import { ToolCalls } from "./tool-calls";
import { MarkdownLite } from "./markdown-lite";

function PartRefusal({ text }: { text: string }) {
  return (
    <Alert variant="destructive" className="my-2">
      <ShieldAlert />
      <AlertDescription className="whitespace-pre-wrap break-words">{text}</AlertDescription>
    </Alert>
  );
}

interface AssistantMessageProps {
  message: MessageItem;
  assistantHarness?: AgentHarness;
  toolResultsByID: Record<string, ToolResultInfo>;
}

export function AssistantMessage({
  message,
  toolResultsByID,
  assistantHarness,
}: AssistantMessageProps) {
  const t = useT();
  const { role, content, tool_calls, reasoning_content, refusal } = message.message;
  const { modelId } = message;
  const avatar = assistantHarness ?? modelId;
  const { text, parts } = extractContent(content);
  const isAssistant = role === "assistant";
  const ordered = assistantHarness && isAssistant ? message.agentParts : undefined;

  const time = formatClockTime(message.createdAt);

  return (
    <Message className="group/msg">
      <MessageAvatar className="size-8">
        {isAssistant ? (
          avatar ? (
            <ProviderIcon protocol={avatar} size={14} decorative={!!assistantHarness} />
          ) : (
            <Sparkles className="size-4" />
          )
        ) : (
          <ShieldAlert className="size-4" />
        )}
      </MessageAvatar>

      <MessageContent>
        {(avatar || time || text) && (
          <MessageHeader className="min-h-8 gap-2 px-0">
            {isAssistant && assistantHarness && (
              <span className="text-[11px] font-medium text-foreground/80">
                {harnessNames[assistantHarness]}
              </span>
            )}
            {isAssistant && modelId && (
              <span className="font-mono text-[11px] font-medium tracking-tight text-foreground/80">
                {modelId}
              </span>
            )}
            {isAssistant && avatar && time && (
              <span aria-hidden className="text-muted-foreground/40">
                ·
              </span>
            )}
            {time && <span className="tabular-nums">{time}</span>}
            {text && (
              <CopyButton
                value={text}
                variant="icon"
                ariaLabel={t("chat_message.copy_aria")}
                className="ml-auto opacity-0 transition-opacity group-hover/msg:opacity-100 focus-visible:opacity-100 pointer-coarse:opacity-100"
              />
            )}
          </MessageHeader>
        )}
        {reasoning_content && <Reasoning text={reasoning_content} streaming={false} />}

        {ordered?.map((part) => {
          switch (part.type) {
            case "tool":
              return <ToolCalls key={part.id} agentTool={part} messageId={message.id} />;
            case "reasoning": {
              const label = t(part.summary ? "agent.reasoning_summary" : "agent.reasoning");
              return (
                <Reasoning
                  key={part.id}
                  text={part.text}
                  agentMessageId={message.id}
                  streaming={false}
                  label={part.truncated ? `${label} · ${t("agent.truncated")}` : label}
                />
              );
            }
            case "text":
              return (
                <Bubble key={part.id} variant="ghost">
                  <BubbleContent>
                    <FoldedContent lines={MESSAGE_FOLD_LINES}>
                      <MarkdownLite text={part.text} />
                    </FoldedContent>
                  </BubbleContent>
                </Bubble>
              );
          }
        })}
        {!ordered && (parts.length > 0 || text || (!tool_calls?.length && !refusal)) && (
          <Bubble variant="ghost">
            <BubbleContent>
              <FoldedContent lines={MESSAGE_FOLD_LINES}>
                {parts.length > 0 && <MultimodalParts parts={parts} />}
                {text && <MarkdownLite text={text} />}
                {!text && parts.length === 0 && <span className="text-muted-foreground">—</span>}
              </FoldedContent>
            </BubbleContent>
          </Bubble>
        )}

        {refusal && <PartRefusal text={refusal} />}

        {tool_calls && tool_calls.length > 0 && (
          <ToolCalls calls={tool_calls} resultsByID={toolResultsByID} />
        )}
      </MessageContent>
    </Message>
  );
}
