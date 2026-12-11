import { useMemo, useState } from "react";
import type { ReactNode } from "react";
import { Card, Input, Table, TableBody, TableCell, TableHeader, TableHeaderCell, TableRow } from "@fluentui/react-components";
import { SearchRegular } from "@fluentui/react-icons";
import { EmptyState } from "./components";
import { useI18n } from "./i18n";

export interface DataColumn<T> {
  id: string;
  label: string;
  render(row: T): ReactNode;
  sortValue?(row: T): string | number;
  align?: "left" | "right";
  className?: string;
}

export function DataTable<T>({ rows, columns, rowKey, searchText, searchPlaceholder, emptyText, toolbar, footer, initialSort }: {
  rows: T[]; columns: DataColumn<T>[]; rowKey(row: T): string; searchText(row: T): string;
  searchPlaceholder: string; emptyText: string; toolbar?: ReactNode; footer?: ReactNode; initialSort?: string | false;
}) {
  const { t, locale } = useI18n();
  const [filter, setFilter] = useState("");
  const [sort, setSort] = useState({ column: initialSort === false ? "" : initialSort ?? columns.find(column => column.sortValue)?.id ?? "", direction: "ascending" as "ascending" | "descending" });
  const filtered = useMemo(() => {
    const query = filter.trim().toLocaleLowerCase(locale);
    const result = rows.filter(row => !query || searchText(row).toLocaleLowerCase(locale).includes(query));
    const column = columns.find(column => column.id === sort.column);
    if (column?.sortValue) result.sort((left, right) => {
      const a = column.sortValue!(left), b = column.sortValue!(right);
      const order = typeof a === "number" && typeof b === "number" ? a - b : String(a).localeCompare(String(b), locale, { numeric: true });
      return sort.direction === "ascending" ? order : -order;
    });
    return result;
  }, [rows, columns, searchText, filter, sort, locale]);

  return <Card className="surface data-table-card">
    <div className="table-toolbar"><div className="table-filter">
      <Input contentBefore={<SearchRegular />} type="search" aria-label={searchPlaceholder} placeholder={searchPlaceholder}
        value={filter} onChange={(_, data) => setFilter(data.value)} />
      <span className="muted table-count">{filter ? t("找到 {count} 项", { count: filtered.length }) : t("共 {count} 项", { count: rows.length })}</span>
    </div>{toolbar}</div>
    <div className="table-scroll">
      <Table size="medium" className="data-table" aria-label={t(searchPlaceholder).replace(/^搜索|^Search /, "")}>
        <TableHeader><TableRow>{columns.map(column => <TableHeaderCell key={column.id} className={column.className}
          sortable={Boolean(column.sortValue)} sortDirection={column.id === sort.column ? sort.direction : undefined}
          button={{
            style: { justifyContent: column.align === "right" ? "flex-end" : "flex-start" },
            onClick: column.sortValue ? () => setSort(previous => ({ column: column.id, direction: previous.column === column.id && previous.direction === "ascending" ? "descending" : "ascending" })) : undefined,
          }}>
          {t(column.label)}
        </TableHeaderCell>)}</TableRow></TableHeader>
        <TableBody>{filtered.map(row => <TableRow key={rowKey(row)}>{columns.map(column => <TableCell key={column.id} className={column.className} style={{ textAlign: column.align }}>{column.render(row)}</TableCell>)}</TableRow>)}
          {!filtered.length && <TableRow><TableCell colSpan={columns.length}><EmptyState text={filter ? "没有匹配的结果，试试其他关键词。" : emptyText} /></TableCell></TableRow>}
        </TableBody>
      </Table>
    </div>
    {footer && <div className="table-footer">{footer}</div>}
  </Card>;
}
