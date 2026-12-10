import type { KeyboardEvent, ReactNode } from "react";
import {
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow
} from "@mui/material";

export interface Column<T> {
  id: string;
  label: string;
  render: (row: T) => ReactNode;
  align?: "left" | "right" | "center";
  width?: number | string;
  /** Hide this column below the desktop breakpoint to keep narrow tables readable. */
  hideOnSmall?: boolean;
}

interface DataTableProps<T> {
  columns: Array<Column<T>>;
  rows: T[];
  getRowKey: (row: T) => string;
  onRowClick?: (row: T) => void;
  ariaLabel?: string;
  dense?: boolean;
  minWidth?: number;
}

export default function DataTable<T>({
  columns,
  rows,
  getRowKey,
  onRowClick,
  ariaLabel,
  dense = false,
  minWidth
}: DataTableProps<T>) {
  const handleKeyDown = (event: KeyboardEvent<HTMLTableRowElement>, row: T) => {
    if (!onRowClick || event.target !== event.currentTarget) {
      return;
    }
    if (event.key === "Enter" || event.key === " ") {
      event.preventDefault();
      onRowClick(row);
    }
  };

  return (
    <TableContainer sx={{ overflowX: "auto" }}>
      <Table size={dense ? "small" : "medium"} aria-label={ariaLabel} sx={minWidth ? { minWidth } : undefined}>
        <TableHead>
          <TableRow>
            {columns.map((column) => (
              <TableCell
                key={column.id}
                align={column.align}
                sx={{
                  width: column.width,
                  display: column.hideOnSmall ? { xs: "none", lg: "table-cell" } : undefined
                }}
              >
                {column.label}
              </TableCell>
            ))}
          </TableRow>
        </TableHead>
        <TableBody>
          {rows.map((row) => (
            <TableRow
              key={getRowKey(row)}
              hover
              onClick={onRowClick ? () => onRowClick(row) : undefined}
              onKeyDown={onRowClick ? (event) => handleKeyDown(event, row) : undefined}
              tabIndex={onRowClick ? 0 : undefined}
              sx={{
                cursor: onRowClick ? "pointer" : "default",
                "&:focus-visible": { outline: "2px solid", outlineColor: "primary.main", outlineOffset: -2 }
              }}
            >
              {columns.map((column) => (
                <TableCell
                  key={column.id}
                  align={column.align}
                  sx={{ display: column.hideOnSmall ? { xs: "none", lg: "table-cell" } : undefined }}
                >
                  {column.render(row)}
                </TableCell>
              ))}
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </TableContainer>
  );
}
