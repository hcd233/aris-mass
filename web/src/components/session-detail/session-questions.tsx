"use client";

import { useState } from "react";
import { ListTree } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Popover, PopoverContent, PopoverTitle, PopoverTrigger } from "@/components/ui/popover";
import {
  TooltipContent,
  TooltipProvider,
  TooltipRoot,
  TooltipTrigger,
} from "@/components/ui/tooltip";
import { useT } from "@/lib/i18n";
import type { SessionQuestionItem } from "@/lib/types";
import { cn, formatInteger } from "@/lib/utils";

interface SessionQuestionsProps {
  questions: SessionQuestionItem[];
  selectedIndex?: number;
  pendingIndex: number | null;
  onSelect: (question: SessionQuestionItem) => void;
}

export function QuestionRail({
  questions,
  selectedIndex,
  pendingIndex,
  onSelect,
}: SessionQuestionsProps) {
  const t = useT();

  return (
    <nav
      aria-label={t("session_detail.questions")}
      className="my-auto hidden max-h-[65%] w-10 shrink-0 flex-col overflow-y-auto overscroll-contain p-1 [scrollbar-width:thin] md:pointer-fine:flex"
    >
      <TooltipProvider>
        {questions.map((question, index) => {
          const active = selectedIndex === question.messageIndex;
          const pending = pendingIndex === question.messageIndex;
          return (
            <TooltipRoot key={question.messageIndex}>
              <TooltipTrigger
                render={
                  <Button
                    type="button"
                    size="icon-xs"
                    variant="ghost"
                    className="group/question w-full"
                    aria-label={`${t("session_detail.question_number").replace("{n}", formatInteger(index + 1))}: ${question.preview || t("session_detail.question_no_text")}`}
                    aria-current={active ? "location" : undefined}
                    aria-busy={pending || undefined}
                    onClick={() => onSelect(question)}
                  >
                    <span
                      aria-hidden
                      className={cn(
                        "h-0.5 w-3 rounded-full bg-muted-foreground group-hover/question:w-5 group-hover/question:bg-foreground group-focus-visible/question:w-5",
                        (active || pending) && "w-5 bg-primary-ink",
                      )}
                    />
                  </Button>
                }
              />
              <TooltipContent side="left" sideOffset={8} className="max-w-72 px-4 py-3">
                <p className="mb-1 text-[11px] text-muted-foreground">
                  {t("session_detail.question_number").replace("{n}", formatInteger(index + 1))}
                </p>
                <p className="text-sm leading-relaxed wrap-anywhere whitespace-pre-wrap">
                  {question.preview || t("session_detail.question_no_text")}
                </p>
              </TooltipContent>
            </TooltipRoot>
          );
        })}
      </TooltipProvider>
    </nav>
  );
}

export function QuestionMenu({
  questions,
  selectedIndex,
  pendingIndex,
  onSelect,
}: SessionQuestionsProps) {
  const t = useT();
  const [open, setOpen] = useState(false);

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        render={
          <Button
            type="button"
            variant="ghost"
            size="icon-lg"
            className="md:pointer-fine:hidden"
            aria-label={t("session_detail.questions")}
            aria-busy={pendingIndex !== null || undefined}
          />
        }
      >
        <ListTree aria-hidden />
      </PopoverTrigger>
      <PopoverContent align="end" className="w-72 max-w-[calc(100vw-1rem)]">
        <PopoverTitle className="px-2">{t("session_detail.questions")}</PopoverTitle>
        <ol className="max-h-[55dvh] overflow-y-auto overscroll-contain p-1">
          {questions.map((question, index) => (
            <li key={question.messageIndex}>
              <Button
                type="button"
                variant="ghost"
                className="h-auto min-h-10 w-full items-start justify-start px-2 py-2 text-start whitespace-normal"
                aria-current={selectedIndex === question.messageIndex ? "location" : undefined}
                onClick={() => {
                  setOpen(false);
                  onSelect(question);
                }}
              >
                <span className="shrink-0 text-xs text-muted-foreground tabular-nums">
                  {formatInteger(index + 1)}
                </span>
                <span className="wrap-anywhere">
                  {question.preview || t("session_detail.question_no_text")}
                </span>
              </Button>
            </li>
          ))}
        </ol>
      </PopoverContent>
    </Popover>
  );
}
