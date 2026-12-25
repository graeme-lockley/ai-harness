import { describe, expect, test } from "bun:test";
import { classifyOutcome } from "../src/outcome";

describe("classifyOutcome", () => {
  test("every transport token is unavailable", () => {
    for (const token of [
      "UND_ERR_CONNECT_TIMEOUT",
      "UND_ERR_BODY_TIMEOUT",
      "UND_ERR_HEADERS_TIMEOUT",
      "UND_ERR_SOCKET",
      "ECONNREFUSED",
      "ECONNRESET",
      "ENOTFOUND",
      "EHOSTUNREACH",
      "fetch failed",
    ]) {
      expect(classifyOutcome(`request failed: ${token}`)).toBe("unavailable");
    }
  });

  test("HTTP 502, 503, 504 and 529 are unavailable", () => {
    expect(classifyOutcome("provider returned HTTP 502")).toBe("unavailable");
    expect(classifyOutcome("503 Service Unavailable")).toBe("unavailable");
    expect(classifyOutcome("status 504 gateway timeout")).toBe("unavailable");
    expect(classifyOutcome("HTTP 529 overloaded")).toBe("unavailable");
  });

  test("HTTP 402 and 429 are unavailable", () => {
    expect(classifyOutcome("HTTP 402 payment required")).toBe("unavailable");
    expect(classifyOutcome("429")).toBe("unavailable");
    expect(classifyOutcome('402: {"message":"quota"}')).toBe("unavailable");
    expect(classifyOutcome("HTTP 429 rate limited")).toBe("unavailable");
    expect(classifyOutcome("status 429")).toBe("unavailable");
  });

  test("billing and quota phrases are unavailable", () => {
    expect(classifyOutcome("provider error: insufficient_balance")).toBe("unavailable");
    expect(classifyOutcome("Insufficient Balance")).toBe("unavailable");
    expect(
      classifyOutcome("You have exceeded your monthly quota. Received Model Group=reasoning"),
    ).toBe("unavailable");
  });

  test("real historical gateway summaries are unavailable", () => {
    expect(
      classifyOutcome(
        '402: {"message":"litellm.APIError: ... Github_copilotException - You have exceeded your monthly quota. ..." ... "code":"402"}',
      ),
    ).toBe("unavailable");
    expect(
      classifyOutcome(
        '402: {"message":"litellm.APIError: ... DeepseekException - {\\"error\\":{\\"message\\":\\"Insufficient Balance ...\\",\\"type\\":\\"insufficient_balance_error\\" ...',
      ),
    ).toBe("unavailable");
    expect(
      classifyOutcome(
        "Request timed out.: Connect Timeout Error (attempted address: 192.168.1.114:4000, timeout: 10000ms) (UND_ERR_CONNECT_TIMEOUT)",
      ),
    ).toBe("unavailable");
  });

  test("Pi's retries failed wrapper carries the underlying failure", () => {
    expect(classifyOutcome("retries failed: Connect Timeout Error (UND_ERR_CONNECT_TIMEOUT)")).toBe("unavailable");
    expect(classifyOutcome("retries failed: 503 Service Unavailable")).toBe("unavailable");
    expect(classifyOutcome("retries failed: HTTP 429")).toBe("unavailable");
    expect(classifyOutcome("retries failed: provider said no")).toBe("stuck");
  });

  test("missing, empty, non-gateway and lookalike messages stay stuck", () => {
    expect(classifyOutcome(undefined)).toBe("stuck");
    expect(classifyOutcome("")).toBe("stuck");
    expect(classifyOutcome("provider said no")).toBe("stuck");
    expect(classifyOutcome("token budget 15020 exceeded")).toBe("stuck");
    expect(classifyOutcome("HTTP 500 internal server error")).toBe("stuck");
    expect(classifyOutcome("exit code 0, HTTP 500 internal server error")).toBe("stuck");
    expect(classifyOutcome("4290 tokens used")).toBe("stuck");
    expect(classifyOutcome('{"outcome":"stuck","summary":"cannot do it"}')).toBe("stuck");
  });
});
