import type { MessageItem } from "@/lib/types";
import { Bubble, BubbleContent } from "@/components/ui/bubble";
import { CopyButton } from "@/components/ui/copy-button";
import { Message, MessageContent, MessageFooter } from "@/components/ui/message";
import { useT } from "@/lib/i18n";
import { extractContent } from "./content-extract";
import { FoldedContent, MESSAGE_FOLD_LINES } from "./folded-content";
import { MultimodalParts } from "./multimodal-parts";
import { MarkdownLite } from "./markdown-lite";

interface UserMessageProps {
  message: MessageItem;
}

export function UserMessage({ message }: UserMessageProps) {
  const t = useT();
  const { content } = message.message;
  const { text, parts } = extractContent(content);

  return (
    <Message align="end" className="group/msg">
      <MessageContent>
        <Bubble variant="secondary" align="end">
          <BubbleContent>
            <FoldedContent lines={MESSAGE_FOLD_LINES}>
              {parts.length > 0 && <MultimodalParts parts={parts} />}
              {text && <MarkdownLite text={text} raw />}
              {!text && parts.length === 0 && <span className="text-muted-foreground">—</span>}
            </FoldedContent>
          </BubbleContent>
        </Bubble>
        {text && (
          <MessageFooter className="opacity-0 transition-opacity group-hover/msg:opacity-100 pointer-coarse:opacity-100">
            <CopyButton value={text} variant="icon" ariaLabel={t("chat_message.copy_aria")} />
          </MessageFooter>
        )}
      </MessageContent>
    </Message>
  );
}
