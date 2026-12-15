
import { getLocale, t } from "../i18n";

const dateFormatters = {
  zh: new Intl.DateTimeFormat("zh-CN", {
    dateStyle: "medium",
    timeStyle: "medium"
  }),
  en: new Intl.DateTimeFormat("en-US", {
    dateStyle: "medium",
    timeStyle: "medium"
  })
};

const timeFormatters = {
  zh: new Intl.DateTimeFormat("zh-CN", {
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit"
  }),
  en: new Intl.DateTimeFormat("en-US", {
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit"
  })
};

const relativeFormatters = {
  zh: new Intl.RelativeTimeFormat("zh-CN", { numeric: "auto" }),
  en: new Intl.RelativeTimeFormat("en-US", { numeric: "auto" })
};

export function formatDate(value?: string): string {
  if (!value) {
    return "—";
  }
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) {
    return "—";
  }
  return dateFormatters[getLocale()].format(date);
}

export function formatTimestamp(value?: string | number): string {
  if (value === undefined || value === null || value === "") {
    return "—";
  }
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) {
    return "—";
  }
  const pad = (part: number) => String(part).padStart(2, "0");
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(
    date.getHours()
  )}:${pad(date.getMinutes())}`;
}

export function formatTimestampSeconds(value?: string | number): string {
  if (value === undefined || value === null || value === "") {
    return "—";
  }
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) {
    return "—";
  }
  const pad = (part: number) => String(part).padStart(2, "0");
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(
    date.getHours()
  )}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`;
}

export function formatTime(value?: string | number): string {
  if (value === undefined || value === null || value === "") {
    return "—";
  }
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) {
    return "—";
  }
  return timeFormatters[getLocale()].format(date);
}

export function formatRelative(value?: string): string {
  if (!value) {
    return "—";
  }
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) {
    return "—";
  }
  const seconds = Math.round((date.getTime() - Date.now()) / 1000);
  const absolutes: Array<[Intl.RelativeTimeFormatUnit, number]> = [
    ["second", 60],
    ["minute", 60],
    ["hour", 24],
    ["day", 30],
    ["month", 12],
    ["year", Number.POSITIVE_INFINITY]
  ];
  let valueNumber = seconds;
  let unit: Intl.RelativeTimeFormatUnit = "second";
  for (const [candidate, limit] of absolutes) {
    if (Math.abs(valueNumber) < limit) {
      unit = candidate;
      break;
    }
    valueNumber = Math.round(valueNumber / limit);
    unit = candidate;
  }
  return relativeFormatters[getLocale()].format(valueNumber, unit);
}

export function formatDuration(start?: string, end?: string): string {
  if (!start) {
    return "—";
  }
  const from = new Date(start).getTime();
  const to = end ? new Date(end).getTime() : Date.now();
  if (Number.isNaN(from) || Number.isNaN(to) || to < from) {
    return "—";
  }
  const seconds = Math.round((to - from) / 1000);
  if (seconds < 60) {
    return t("{0} 秒", [seconds]);
  }
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) {
    return t("{0} 分 {1} 秒", [minutes, seconds % 60]);
  }
  const hours = Math.floor(minutes / 60);
  return t("{0} 小时 {1} 分", [hours, minutes % 60]);
}

export function formatUptime(seconds?: number): string {
  if (!seconds || seconds < 0) {
    return "—";
  }
  const days = Math.floor(seconds / 86400);
  const hours = Math.floor((seconds % 86400) / 3600);
  const minutes = Math.floor((seconds % 3600) / 60);
  if (days > 0) {
    return t("{0} 天 {1} 小时", [days, hours]);
  }
  if (hours > 0) {
    return t("{0} 小时 {1} 分", [hours, minutes]);
  }
  return t("{0} 分", [minutes]);
}

export function shortId(value?: string, length = 10): string {
  if (!value) {
    return "—";
  }
  if (value.length <= length) {
    return value;
  }
  return `${value.slice(0, length)}…`;
}

export function percent(value: number, total: number): number {
  if (total <= 0) {
    return 0;
  }
  return Math.min(100, Math.max(0, Math.round((value / total) * 100)));
}
