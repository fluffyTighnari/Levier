import type { ReactNode } from "react";
import { Box, Divider, Link, Typography } from "@mui/material";

import { colors } from "../theme";

interface MarkdownPreviewProps {
  content: string;
  ariaLabel?: string;
}

function safeHref(href: string): string | undefined {
  const value = href.trim();
  if (/^(https?:|mailto:|#|\/)/i.test(value)) {
    return value;
  }
  return undefined;
}

function renderInline(text: string, keyPrefix: string): ReactNode[] {
  const pattern = /(`[^`]+`)|(\[[^\]]+\]\([^)\s]+(?:\s+"[^"]*")?\))|(\*\*[^*]+\*\*)|(\*[^*]+\*)/g;
  const nodes: ReactNode[] = [];
  let cursor = 0;
  let index = 0;
  let match: RegExpExecArray | null;
  while ((match = pattern.exec(text)) !== null) {
    if (match.index > cursor) {
      nodes.push(text.slice(cursor, match.index));
    }
    const token = match[0];
    const key = `${keyPrefix}-${index}`;
    index += 1;
    if (token.startsWith("`")) {
      nodes.push(
        <Box
          key={key}
          component="code"
          sx={{
            px: 0.65,
            py: "1px",
            borderRadius: 0.75,
            border: `1px solid ${colors.line}`,
            backgroundColor: colors.surfaceSunken,
            fontFamily: (theme) => theme.fonts.mono,
            fontSize: "0.88em",
            color: colors.ink
          }}
        >
          {token.slice(1, -1)}
        </Box>
      );
    } else if (token.startsWith("[")) {
      const link = /^\[([^\]]+)\]\(([^)\s]+)(?:\s+"[^"]*")?\)$/.exec(token);
      const label = link?.[1] ?? token;
      const href = link ? safeHref(link[2]) : undefined;
      if (href) {
        nodes.push(
          <Link
            key={key}
            href={href}
            target={href.startsWith("http") ? "_blank" : undefined}
            rel={href.startsWith("http") ? "noopener noreferrer" : undefined}
            underline="hover"
            sx={{ color: colors.primary, fontWeight: 500, wordBreak: "break-word" }}
          >
            {renderInline(label, `${key}-label`)}
          </Link>
        );
      } else {
        nodes.push(label);
      }
    } else if (token.startsWith("**")) {
      nodes.push(
        <Box key={key} component="strong" sx={{ color: colors.ink, fontWeight: 600 }}>
          {renderInline(token.slice(2, -2), `${key}-strong`)}
        </Box>
      );
    } else {
      nodes.push(
        <Box key={key} component="em" sx={{ fontStyle: "italic" }}>
          {renderInline(token.slice(1, -1), `${key}-em`)}
        </Box>
      );
    }
    cursor = match.index + token.length;
  }
  if (cursor < text.length) {
    nodes.push(text.slice(cursor));
  }
  return nodes;
}

function listItemMatch(line: string) {
  return /^(\s*)([-*+]|\d+\.)\s+(.*)$/.exec(line);
}

function tableSeparator(line: string) {
  return /^\s*\|?\s*:?-{2,}:?\s*(?:\|\s*:?-{2,}:?\s*)+\|?\s*$/.test(line);
}

function tableCells(line: string) {
  let value = line.trim();
  if (value.startsWith("|")) {
    value = value.slice(1);
  }
  if (value.endsWith("|")) {
    value = value.slice(0, -1);
  }
  return value.split("|").map((cell) => cell.trim());
}

function isBlockStart(lines: string[], index: number) {
  const line = lines[index] ?? "";
  return (
    !line.trim() ||
    /^\s*(```+|~~~+)/.test(line) ||
    /^#{1,6}\s+/.test(line) ||
    /^\s*>/.test(line) ||
    /^\s{0,3}([-*_])(?:\s*\1){2,}\s*$/.test(line) ||
    listItemMatch(line) !== null ||
    (line.includes("|") && tableSeparator(lines[index + 1] ?? ""))
  );
}

function parseBlocks(source: string, keyPrefix = "md"): ReactNode[] {
  const lines = source.replace(/\r\n?/g, "\n").split("\n");
  const blocks: ReactNode[] = [];
  let index = 0;

  while (index < lines.length) {
    const line = lines[index];
    if (!line.trim()) {
      index += 1;
      continue;
    }

    const fence = /^\s*(```+|~~~+)(.*)$/.exec(line);
    if (fence) {
      const marker = fence[1];
      const language = fence[2].trim();
      const code: string[] = [];
      index += 1;
      while (index < lines.length) {
        const candidate = lines[index];
        if (candidate.trim().startsWith(marker[0].repeat(marker.length))) {
          index += 1;
          break;
        }
        code.push(candidate);
        index += 1;
      }
      blocks.push(
        <Box key={`${keyPrefix}-code-${index}`} sx={{ my: 1.25 }}>
          {language ? (
            <Typography
              variant="caption"
              className="mono"
              color="text.secondary"
              component="div"
              sx={{ mb: 0.4, fontSize: 10.5 }}
            >
              {language}
            </Typography>
          ) : null}
          <Box
            component="pre"
            sx={{
              m: 0,
              p: 1.5,
              overflow: "auto",
              borderRadius: 1.25,
              border: `1px solid ${colors.line}`,
              backgroundColor: colors.surfaceSunken,
              color: colors.ink,
              fontFamily: (theme) => theme.fonts.mono,
              fontSize: 12,
              lineHeight: 1.65,
              whiteSpace: "pre"
            }}
          >
            <Box component="code">{code.join("\n")}</Box>
          </Box>
        </Box>
      );
      continue;
    }

    const heading = /^(#{1,6})\s+(.*?)\s*#*\s*$/.exec(line);
    if (heading) {
      const level = heading[1].length;
      const tag = `h${level}` as "h1" | "h2" | "h3" | "h4" | "h5" | "h6";
      const sizes: Record<number, { fontSize: number; mt: number; mb: number }> = {
        1: { fontSize: 26, mt: 1.5, mb: 1.25 },
        2: { fontSize: 21, mt: 1.75, mb: 1 },
        3: { fontSize: 17, mt: 1.5, mb: 0.75 },
        4: { fontSize: 15, mt: 1.25, mb: 0.75 },
        5: { fontSize: 14, mt: 1.25, mb: 0.5 },
        6: { fontSize: 13, mt: 1.25, mb: 0.5 }
      };
      const style = sizes[level] ?? sizes[6];
      blocks.push(
        <Typography
          key={`${keyPrefix}-h-${index}`}
          component={tag}
          sx={{
            mt: style.mt,
            mb: style.mb,
            color: colors.ink,
            fontFamily: (theme) => theme.fonts.display,
            fontWeight: 500,
            lineHeight: 1.2,
            fontSize: style.fontSize,
            pb: level <= 2 ? 0.5 : 0,
            borderBottom: level <= 2 ? `1px solid ${colors.lineSoft}` : 0
          }}
        >
          {renderInline(heading[2], `${keyPrefix}-h-${index}`)}
        </Typography>
      );
      index += 1;
      continue;
    }

    if (/^\s{0,3}([-*_])(?:\s*\1){2,}\s*$/.test(line)) {
      blocks.push(<Divider key={`${keyPrefix}-hr-${index}`} sx={{ my: 1.5 }} />);
      index += 1;
      continue;
    }

    if (/^\s*>/.test(line)) {
      const quoteLines: string[] = [];
      while (index < lines.length && /^\s*>/.test(lines[index])) {
        quoteLines.push(lines[index].replace(/^\s*>\s?/, ""));
        index += 1;
      }
      blocks.push(
        <Box
          key={`${keyPrefix}-quote-${index}`}
          sx={{
            my: 1.25,
            pl: 1.5,
            py: 0.25,
            borderLeft: `3px solid ${colors.primaryLight}`,
            color: colors.inkSecondary
          }}
        >
          {parseBlocks(quoteLines.join("\n"), `${keyPrefix}-quote-${index}`)}
        </Box>
      );
      continue;
    }

    if (line.includes("|") && tableSeparator(lines[index + 1] ?? "")) {
      const header = tableCells(line);
      index += 2;
      const rows: string[][] = [];
      while (index < lines.length && lines[index].trim() && lines[index].includes("|")) {
        rows.push(tableCells(lines[index]));
        index += 1;
      }
      blocks.push(
        <Box key={`${keyPrefix}-table-${index}`} sx={{ my: 1.25, overflowX: "auto" }}>
          <Box
            component="table"
            sx={{
              width: "100%",
              borderCollapse: "collapse",
              fontSize: 12.5,
              "& th, & td": {
                border: `1px solid ${colors.line}`,
                px: 1.25,
                py: 0.75,
                textAlign: "left",
                verticalAlign: "top"
              },
              "& th": { backgroundColor: colors.surfaceSunken, color: colors.ink, fontWeight: 600 }
            }}
          >
            <Box component="thead">
              <Box component="tr">
                {header.map((cell, cellIndex) => (
                  <Box component="th" key={cellIndex}>
                    {renderInline(cell, `${keyPrefix}-th-${index}-${cellIndex}`)}
                  </Box>
                ))}
              </Box>
            </Box>
            <Box component="tbody">
              {rows.map((row, rowIndex) => (
                <Box component="tr" key={rowIndex}>
                  {header.map((_, cellIndex) => (
                    <Box component="td" key={cellIndex}>
                      {renderInline(row[cellIndex] ?? "", `${keyPrefix}-td-${index}-${rowIndex}-${cellIndex}`)}
                    </Box>
                  ))}
                </Box>
              ))}
            </Box>
          </Box>
        </Box>
      );
      continue;
    }

    if (listItemMatch(line)) {
      const ordered = /^\s*\d+\.\s+/.test(line);
      const items: Array<{ indent: number; content: string }> = [];
      while (index < lines.length) {
        const match = listItemMatch(lines[index]);
        if (!match) {
          break;
        }
        items.push({ indent: Math.floor(match[1].replace(/\t/g, "  ").length / 2), content: match[3] });
        index += 1;
      }
      blocks.push(
        <Box
          key={`${keyPrefix}-list-${index}`}
          component={ordered ? "ol" : "ul"}
          sx={{
            my: 1,
            pl: 2.5,
            "& li": { my: 0.3, lineHeight: 1.75 }
          }}
        >
          {items.map((item, itemIndex) => (
            <Box
              component="li"
              key={itemIndex}
              sx={{ pl: item.indent > 0 ? item.indent * 1.5 : 0 }}
            >
              {renderInline(item.content, `${keyPrefix}-li-${index}-${itemIndex}`)}
            </Box>
          ))}
        </Box>
      );
      continue;
    }

    const paragraphLines = [line];
    index += 1;
    while (index < lines.length && !isBlockStart(lines, index)) {
      paragraphLines.push(lines[index]);
      index += 1;
    }
    blocks.push(
      <Typography
        key={`${keyPrefix}-p-${index}`}
        component="p"
        sx={{
          m: 0,
          my: 1,
          color: colors.inkSecondary,
          fontSize: 13.5,
          lineHeight: 1.75,
          overflowWrap: "anywhere"
        }}
      >
        {renderInline(paragraphLines.join(" "), `${keyPrefix}-p-${index}`)}
      </Typography>
    );
  }

  return blocks;
}

export default function MarkdownPreview({ content, ariaLabel }: MarkdownPreviewProps) {
  return (
    <Box
      data-testid="markdown-preview"
      aria-label={ariaLabel}
      sx={{
        height: "100%",
        minHeight: 0,
        overflow: "auto",
        px: { xs: 1.5, sm: 2.5 },
        py: 1,
        backgroundColor: colors.surface,
        color: colors.inkSecondary,
        fontSize: 13.5,
        lineHeight: 1.75
      }}
    >
      <Box sx={{ maxWidth: 880, mx: "auto" }}>{parseBlocks(content)}</Box>
    </Box>
  );
}
