import { ArrowDown, ArrowUp, ArrowUpDown } from "lucide-react";
import { Button } from "@/components/ui/button";
import { TableHead } from "@/components/ui/table";
import { cn } from "@/lib/utils";

export function SortableHead<Field extends string>({
  label,
  field,
  sortField,
  sort,
  onSort,
  className,
}: {
  label: string;
  field: Field;
  sortField: Field;
  sort: "asc" | "desc";
  onSort: (field: Field) => void;
  className?: string;
}) {
  const active = sortField === field;
  const direction = sort === "asc" ? "ascending" : "descending";
  const Icon = !active ? ArrowUpDown : sort === "asc" ? ArrowUp : ArrowDown;
  return (
    <TableHead className={className} aria-sort={active ? direction : undefined}>
      <Button
        type="button"
        variant="ghost"
        size="xs"
        className={cn(
          "-mx-1.5 h-8 min-w-0 gap-1 px-1.5 font-semibold has-data-[icon=inline-end]:pr-1.5 focus-visible:outline-2 focus-visible:outline-primary-ink",
          active && "text-primary-ink",
        )}
        onClick={() => onSort(field)}
      >
        {/* 列宽已按三语预算，避免按钮再次按跨字段的最长译文占宽。 */}
        <span>{label}</span>
        <Icon data-icon="inline-end" aria-hidden="true" />
      </Button>
    </TableHead>
  );
}
