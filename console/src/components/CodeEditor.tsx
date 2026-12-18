import { useMemo, useRef } from "react";
import type { CSSProperties, KeyboardEvent } from "react";
import { Box, useTheme } from "@mui/material";

import { colors } from "../theme";

export type CodeLanguage =
  | "python"
  | "javascript"
  | "typescript"
  | "json"
  | "yaml"
  | "shell"
  | "text";

type CodeTokenType =
  | "plain"
  | "keyword"
  | "string"
  | "comment"
  | "number"
  | "decorator"
  | "function"
  | "type"
  | "operator"
  | "identifier"
  | "key";

export interface CodeToken {
  type: CodeTokenType;
  value: string;
}

const KEYWORDS: Record<CodeLanguage, Set<string>> = {
  python: new Set(
    "False None True and as assert async await break class continue def del elif else except finally for from global if import in is lambda nonlocal not or pass raise return try while with yield match case".split(
      " "
    )
  ),
  javascript: new Set(
    "async await break case catch class const continue debugger default delete do else export extends finally for from function if import in instanceof let new of return static super switch this throw try typeof var void while with yield".split(
      " "
    )
  ),
  typescript: new Set(
    "abstract any as asserts async await boolean break case catch class const constructor continue debugger declare default delete do else enum export extends finally for from function get if implements import in infer instanceof interface is keyof let module namespace never new number of private protected public readonly require return set static string super switch symbol this throw try type typeof undefined unknown var void while with yield".split(
      " "
    )
  ),
  json: new Set("true false null".split(" ")),
  yaml: new Set("true false null yes no on off".split(" ")),
  shell: new Set(
    "if then else elif fi for while do done case esac function in export local readonly unset echo cd source return exit set".split(
      " "
    )
  ),
  text: new Set()
};

const TOKEN_COLORS: Record<CodeTokenType, CSSProperties> = {
  plain: { color: colors.ink },
  identifier: { color: colors.ink },
  keyword: { color: "#8a3d8f", fontWeight: 600 },
  string: { color: "#2f6b50" },
  comment: { color: "#8b857a", fontStyle: "italic" },
  number: { color: colors.primary },
  decorator: { color: colors.primary, fontWeight: 600 },
  function: { color: "#1a5a8c" },
  type: { color: "#0f766e" },
  key: { color: colors.navy },
  operator: { color: "#6f6a60" }
};

export function languageForPath(path: string): CodeLanguage {
  const extension = path.toLowerCase().split(".").pop() ?? "";
  switch (extension) {
    case "py":
    case "pyi":
      return "python";
    case "js":
    case "jsx":
    case "mjs":
    case "cjs":
      return "javascript";
    case "ts":
    case "tsx":
      return "typescript";
    case "json":
      return "json";
    case "yaml":
    case "yml":
      return "yaml";
    case "sh":
    case "bash":
    case "zsh":
      return "shell";
    default:
      return "text";
  }
}

function isIdentifierStart(char: string) {
  return /[A-Za-z_$\u0080-\uFFFF]/.test(char);
}

function isIdentifierPart(char: string) {
  return /[A-Za-z0-9_$\u0080-\uFFFF]/.test(char);
}

function scanString(source: string, start: number, quote: string, multiline: boolean) {
  let index = start + 1;
  while (index < source.length) {
    const char = source[index];
    if (char === "\\") {
      index += 2;
      continue;
    }
    if (char === quote) {
      return index + 1;
    }
    if (!multiline && char === "\n") {
      return index;
    }
    index += 1;
  }
  return source.length;
}

/**
 * A lightweight, dependency-free highlighter. It intentionally performs no
 * static analysis: it only separates comments, strings, numbers, keywords,
 * decorators and identifier categories so code stays readable.
 */
export function tokenizeCode(source: string, language: CodeLanguage): CodeToken[] {
  if (language === "text") {
    return [{ type: "plain", value: source }];
  }
  const tokens: CodeToken[] = [];
  const keywords = KEYWORDS[language];
  const hashComments = language === "python" || language === "yaml" || language === "shell";
  const slashComments = language === "javascript" || language === "typescript";
  let index = 0;
  let atLineStart = true;
  let pendingName: "function" | "type" | null = null;

  const push = (type: CodeTokenType, value: string) => {
    if (value) {
      tokens.push({ type, value });
    }
  };

  while (index < source.length) {
    const char = source[index];
    const next = source[index + 1] ?? "";

    if (char === "\n") {
      push("plain", char);
      index += 1;
      atLineStart = true;
      pendingName = null;
      continue;
    }
    if (char === " " || char === "\t" || char === "\r") {
      let end = index + 1;
      while (end < source.length && /[ \t\r]/.test(source[end])) {
        end += 1;
      }
      push("plain", source.slice(index, end));
      index = end;
      continue;
    }

    if (hashComments && char === "#") {
      let end = index;
      while (end < source.length && source[end] !== "\n") {
        end += 1;
      }
      push("comment", source.slice(index, end));
      index = end;
      continue;
    }
    if (slashComments && char === "/" && next === "/") {
      let end = index;
      while (end < source.length && source[end] !== "\n") {
        end += 1;
      }
      push("comment", source.slice(index, end));
      index = end;
      continue;
    }
    if (slashComments && char === "/" && next === "*") {
      let end = source.indexOf("*/", index + 2);
      end = end === -1 ? source.length : end + 2;
      push("comment", source.slice(index, end));
      index = end;
      continue;
    }

    if (language === "python" && char === "@" && isIdentifierStart(next)) {
      let end = index + 1;
      while (end < source.length && /[A-Za-z0-9_.]/.test(source[end])) {
        end += 1;
      }
      push("decorator", source.slice(index, end));
      index = end;
      atLineStart = false;
      continue;
    }

    const triple =
      language === "python" &&
      (source.startsWith('"""', index) || source.startsWith("'''", index));

    if (triple) {
      const quote = char;
      let cursor = index + 3;
      while (cursor < source.length) {
        if (source[cursor] === "\\") {
          cursor += 2;
          continue;
        }
        if (source.startsWith(quote.repeat(3), cursor)) {
          cursor += 3;
          break;
        }
        cursor += 1;
      }
      push("string", source.slice(index, Math.min(cursor, source.length)));
      index = Math.min(cursor, source.length);
      atLineStart = false;
      pendingName = null;
      continue;
    }
    if (char === '"' || char === "'" || (char === "`" && (language === "javascript" || language === "typescript"))) {
      const end = scanString(source, index, char, char === "`");
      const value = source.slice(index, end);
      let type: CodeTokenType = "string";
      if (language === "json") {
        let cursor = end;
        while (cursor < source.length && /[ \t\r\n]/.test(source[cursor])) {
          cursor += 1;
        }
        if (source[cursor] === ":") {
          type = "key";
        }
      }
      push(type, value);
      index = end;
      atLineStart = false;
      pendingName = null;
      continue;
    }

    if (/[0-9]/.test(char) || (char === "." && /[0-9]/.test(next))) {
      const match = source
        .slice(index)
        .match(/^(?:0[xX][0-9a-fA-F]+|0[bB][01]+|\d+(?:\.\d+)?(?:[eE][+-]?\d+)?|\.\d+)/);
      const value = match?.[0] ?? char;
      push("number", value);
      index += value.length;
      atLineStart = false;
      pendingName = null;
      continue;
    }

    if (isIdentifierStart(char)) {
      let end = index + 1;
      while (end < source.length && isIdentifierPart(source[end])) {
        end += 1;
      }
      const word = source.slice(index, end);
      let type: CodeTokenType = "identifier";
      if (keywords.has(word)) {
        type = "keyword";
        if (word === "def" || word === "function") {
          pendingName = "function";
        } else if (word === "class" || word === "interface" || word === "type" || word === "enum") {
          pendingName = "type";
        }
      } else if (pendingName) {
        type = pendingName;
        pendingName = null;
      } else if (/^[A-Z]/.test(word)) {
        type = "type";
      } else if (language === "yaml" && atLineStart) {
        let cursor = end;
        while (cursor < source.length && (source[cursor] === " " || source[cursor] === "\t")) {
          cursor += 1;
        }
        if (source[cursor] === ":") {
          type = "key";
        }
      } else {
        let cursor = end;
        while (cursor < source.length && /[ \t]/.test(source[cursor])) {
          cursor += 1;
        }
        if (source[cursor] === "(") {
          type = "function";
        }
      }
      push(type, word);
      index = end;
      atLineStart = false;
      continue;
    }

    const operatorMatch = source
      .slice(index)
      .match(/^(?:=>|==|!=|<=|>=|:=|->|::|\*\*|\/\/|&&|\|\||\?\?|\+=|-=|\*=|\/=)/);
    if (operatorMatch) {
      push("operator", operatorMatch[0]);
      index += operatorMatch[0].length;
      atLineStart = false;
      pendingName = null;
      continue;
    }

    push("operator", char);
    index += 1;
    atLineStart = false;
    pendingName = null;
  }
  return tokens;
}

interface CodeEditorProps {
  value: string;
  onChange: (value: string) => void;
  fileName?: string;
  ariaLabel: string;
  onSave?: () => void;
  height?: number | string;
  minHeight?: number;
}

const LINE_HEIGHT = 22;
const INDENT = "    ";

export default function CodeEditor({
  value,
  onChange,
  fileName = "",
  ariaLabel,
  onSave,
  height = "100%",
  minHeight = 120
}: CodeEditorProps) {
  const theme = useTheme();
  const preRef = useRef<HTMLPreElement | null>(null);
  const gutterRef = useRef<HTMLDivElement | null>(null);
  const textareaRef = useRef<HTMLTextAreaElement | null>(null);
  const language = languageForPath(fileName);
  const tokens = useMemo(() => tokenizeCode(value, language), [value, language]);
  const lineCount = useMemo(() => Math.max(1, value.split("\n").length), [value]);
  const gutterWidth = Math.max(42, String(lineCount).length * 8 + 22);

  const syncScroll = (textarea: HTMLTextAreaElement) => {
    const pre = preRef.current;
    if (pre) {
      pre.scrollTop = textarea.scrollTop;
      pre.scrollLeft = textarea.scrollLeft;
    }
    if (gutterRef.current) {
      gutterRef.current.style.transform = `translateY(${-textarea.scrollTop}px)`;
    }
  };

  const setSelection = (start: number, end: number) => {
    window.requestAnimationFrame(() => {
      const textarea = textareaRef.current;
      if (!textarea) {
        return;
      }
      textarea.selectionStart = start;
      textarea.selectionEnd = end;
    });
  };

  const handleKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "s") {
      event.preventDefault();
      onSave?.();
      return;
    }
    if (event.key !== "Tab") {
      return;
    }
    event.preventDefault();
    const textarea = event.currentTarget;
    const start = textarea.selectionStart;
    const end = textarea.selectionEnd;
    const lineStart = value.lastIndexOf("\n", start - 1) + 1;
    let lineEnd = value.indexOf("\n", end);
    if (lineEnd === -1) {
      lineEnd = value.length;
    }

    if (event.shiftKey) {
      const block = value.slice(lineStart, lineEnd);
      let removedAtStart = 0;
      const nextBlock = block
        .split("\n")
        .map((line, index) => {
          const match = line.match(/^ {1,4}/);
          const remove = match ? match[0].length : 0;
          if (index === 0) {
            removedAtStart = Math.min(remove, Math.max(0, start - lineStart));
          }
          return line.slice(remove);
        })
        .join("\n");
      if (nextBlock === block) {
        return;
      }
      onChange(value.slice(0, lineStart) + nextBlock + value.slice(lineEnd));
      const nextStart = Math.max(lineStart, start - removedAtStart);
      setSelection(nextStart, Math.max(nextStart, end - (block.length - nextBlock.length)));
      return;
    }

    if (start === end) {
      onChange(value.slice(0, start) + INDENT + value.slice(end));
      setSelection(start + INDENT.length, start + INDENT.length);
      return;
    }

    const block = value.slice(lineStart, lineEnd);
    const nextBlock = block
      .split("\n")
      .map((line) => INDENT + line)
      .join("\n");
    onChange(value.slice(0, lineStart) + nextBlock + value.slice(lineEnd));
    setSelection(start + INDENT.length, end + INDENT.length);
  };

  const sharedTextStyle = {
    fontFamily: theme.fonts.mono,
    fontSize: 13.5,
    lineHeight: `${LINE_HEIGHT}px`,
    tabSize: 4,
    whiteSpace: "pre" as const,
    boxSizing: "border-box" as const
  };

  return (
    <Box
      data-testid="code-editor"
      data-language={language}
      sx={{
        display: "flex",
        height,
        minHeight,
        border: "1px solid",
        borderColor: "transparent",
        borderRadius: 1.25,
        backgroundColor: colors.surface,
        overflow: "hidden",
        "&:focus-within": {
          borderColor: colors.primary
        }
      }}
    >
      <Box
        aria-hidden="true"
        sx={{
          position: "relative",
          width: gutterWidth,
          flexShrink: 0,
          overflow: "hidden",
          backgroundColor: colors.surfaceSunken,
          borderRight: `1px solid ${colors.line}`,
          userSelect: "none"
        }}
      >
        <Box
          ref={gutterRef}
          sx={{
            position: "absolute",
            inset: "0 0 auto 0",
            pt: "12px",
            pb: "12px",
            pr: "10px",
            color: colors.inkMuted,
            fontFamily: theme.fonts.mono,
            fontSize: 12,
            lineHeight: `${LINE_HEIGHT}px`,
            textAlign: "right",
            whiteSpace: "pre",
            willChange: "transform"
          }}
        >
          {Array.from({ length: lineCount }, (_, index) => (
            <Box component="div" key={index}>
              {index + 1}
            </Box>
          ))}
        </Box>
      </Box>

      <Box sx={{ position: "relative", flex: 1, minWidth: 0, minHeight: 0 }}>
        <Box
          component="pre"
          ref={preRef}
          aria-hidden="true"
          sx={{
            ...sharedTextStyle,
            position: "absolute",
            inset: 0,
            m: 0,
            p: "12px 16px",
            overflow: "auto",
            pointerEvents: "none",
            color: colors.ink,
            scrollbarWidth: "none",
            "&::-webkit-scrollbar": { display: "none" }
          }}
        >
          {tokens.map((token, index) => (
            <span key={index} style={TOKEN_COLORS[token.type]}>
              {token.value}
            </span>
          ))}
          {value.endsWith("\n") ? "\n" : null}
        </Box>
        <Box
          component="textarea"
          ref={textareaRef}
          aria-label={ariaLabel}
          value={value}
          onChange={(event) => onChange(event.target.value)}
          onScroll={(event) => syncScroll(event.currentTarget)}
          onKeyDown={handleKeyDown}
          wrap="off"
          spellCheck={false}
          autoCapitalize="off"
          autoCorrect="off"
          sx={{
            ...sharedTextStyle,
            position: "absolute",
            inset: 0,
            width: "100%",
            height: "100%",
            m: 0,
            p: "12px 16px",
            border: 0,
            outline: "none",
            resize: "none",
            overflow: "auto",
            backgroundColor: "transparent",
            color: "transparent",
            caretColor: colors.ink,
            WebkitTextFillColor: "transparent",
            "&::selection": {
              backgroundColor: "rgba(164, 71, 44, 0.22)"
            }
          }}
        />
      </Box>
    </Box>
  );
}
