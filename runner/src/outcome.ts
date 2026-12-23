// Classification of a Pi assistant error: a transport or gateway failure is unavailable, not
// stuck. The match list lives here so the runner and its tests share one definition.
import type { Outcome } from "./protocol";

const transportTokens = [
  "UND_ERR_CONNECT_TIMEOUT",
  "UND_ERR_BODY_TIMEOUT",
  "UND_ERR_HEADERS_TIMEOUT",
  "UND_ERR_SOCKET",
  "ECONNREFUSED",
  "ECONNRESET",
  "ENOTFOUND",
  "EHOSTUNREACH",
  "fetch failed",
];

// A standalone HTTP 502, 503, 504 or 529 status from the provider.
const gatewayStatus = /\b(?:502|503|504|529)\b/;

// classifyOutcome returns unavailable when errorMessage names a model-gateway transport failure
// or an HTTP 502/503/504/529 status, and stuck for anything else.
export function classifyOutcome(errorMessage: string | undefined): Outcome {
  if (!errorMessage) return "stuck";
  const lower = errorMessage.toLowerCase();
  if (transportTokens.some((token) => lower.includes(token.toLowerCase()))) return "unavailable";
  if (gatewayStatus.test(errorMessage)) return "unavailable";
  return "stuck";
}
