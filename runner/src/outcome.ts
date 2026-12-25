// Classification of a Pi assistant error: a transport, gateway, or billing/quota failure is
// unavailable, not stuck. The match list lives here so the runner and its tests share one
// definition.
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

// A standalone HTTP 402, 429, 502, 503, 504 or 529 status from the provider.
const gatewayStatus = /\b(?:402|429|502|503|504|529)\b/;

// Billing and quota refusals from the provider (HTTP 402/429 bodies and error messages).
const gatewayPhrases = [
  "insufficient_balance",
  "insufficient balance",
  "exceeded your monthly quota",
];

// classifyOutcome returns unavailable when errorMessage names a model-gateway transport failure,
// an HTTP 402/429/502/503/504/529 status, or a billing/quota refusal, and stuck for anything
// else.
export function classifyOutcome(errorMessage: string | undefined): Outcome {
  if (!errorMessage) return "stuck";
  const lower = errorMessage.toLowerCase();
  if (transportTokens.some((token) => lower.includes(token.toLowerCase()))) return "unavailable";
  if (gatewayStatus.test(errorMessage)) return "unavailable";
  if (gatewayPhrases.some((phrase) => lower.includes(phrase))) return "unavailable";
  return "stuck";
}
