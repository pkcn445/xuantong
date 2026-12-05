/**
 * MCP 客户端与通用小工具。
 *
 * 从 index.js 抽出来，供 Host 桥（xuantong 工具）与作战编排引擎（xuantong_ops）
 * 共用同一套端点规范化、调用与结果解析逻辑。
 */

import { extractTaskID } from '../result.js';

export { extractTaskID };

export const TOOL_TIMEOUT_MS = 10 * 60 * 1000;
export const VERIFY_TIMEOUT_MS = 8000;
export const MAX_RESULT_CHARS = 60 * 1024;

export function normalizeEndpoint(input) {
  const raw = String(input || '').trim();
  if (!raw) return '';
  const withScheme = /^[a-z][a-z0-9+.-]*:\/\//i.test(raw) ? raw : `http://${raw}`;
  let url;
  try {
    url = new URL(withScheme);
  } catch (err) {
    return '';
  }
  if (url.protocol !== 'http:' && url.protocol !== 'https:') return '';
  let path = url.pathname.replace(/\/+$/, '');
  if (!path || path === '/' || path === '/api/v1') path = '/mcp';
  url.pathname = path;
  url.search = '';
  url.hash = '';
  return url.toString().replace(/\/+$/, '');
}

export function maskKey(key) {
  const text = String(key || '');
  if (!text) return '';
  if (text.length <= 8) return `${text.slice(0, 1)}••••`;
  return `${text.slice(0, 4)}••••${text.slice(-3)}`;
}

export function clip(text, limit) {
  const value = String(text == null ? '' : text);
  return value.length > limit ? `${value.slice(0, limit)}\n…（结果已截断）` : value;
}

export function asRecord(value) {
  return value && typeof value === 'object' && !Array.isArray(value) ? value : null;
}

export function toolText(result) {
  if (!result || !Array.isArray(result.content)) return '';
  return result.content
    .filter((part) => part && part.type === 'text' && typeof part.text === 'string')
    .map((part) => part.text)
    .join('\n');
}

export class McpError extends Error {
  constructor(code, message, data) {
    super(message || String(code));
    this.name = 'McpError';
    this.code = code;
    this.data = data;
  }
}

export class McpClient {
  constructor(endpoint, key) {
    this.endpoint = endpoint;
    this.key = key;
    this.seq = 0;
  }

  async request(method, params, signal, timeoutMs) {
    const id = ++this.seq;
    const controller = new AbortController();
    const timeout = setTimeout(() => controller.abort(), timeoutMs || TOOL_TIMEOUT_MS);
    const onAbort = () => controller.abort();
    if (signal) {
      if (signal.aborted) controller.abort();
      else signal.addEventListener('abort', onAbort, { once: true });
    }
    let response;
    let text = '';
    try {
      response = await fetch(this.endpoint, {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          Accept: 'application/json',
          Authorization: `Bearer ${this.key}`,
        },
        body: JSON.stringify({
          jsonrpc: '2.0',
          id,
          method,
          params: params || {},
        }),
        signal: controller.signal,
      });
      text = await response.text();
    } catch (err) {
      if (err && err.name === 'AbortError') throw new McpError('timeout', '请求超时');
      throw err;
    } finally {
      clearTimeout(timeout);
      if (signal) signal.removeEventListener('abort', onAbort);
    }

    let body = null;
    if (text) {
      try {
        body = JSON.parse(text);
      } catch (err) {
        body = null;
      }
    }
    if (!response.ok) {
      if (body && body.error) throw new McpError(body.error.code, body.error.message, body.error.data);
      if (response.status === 401) throw new McpError(-32001, 'MCP key 无效或已禁用');
      throw new McpError('http', `HTTP ${response.status}`);
    }
    if (!body) throw new McpError('http', 'MCP 返回空响应');
    if (body.error) throw new McpError(body.error.code, body.error.message, body.error.data);
    return body.result;
  }

  async initialize(signal, timeoutMs) {
    return this.request(
      'initialize',
      {
        protocolVersion: '2025-06-18',
        capabilities: {},
        clientInfo: { name: 'dsh-xuantong-agent', version: '2.0.0' },
      },
      signal,
      timeoutMs
    );
  }

  async listTools(signal, timeoutMs) {
    const result = await this.request('tools/list', {}, signal, timeoutMs);
    return Array.isArray(result && result.tools) ? result.tools : [];
  }

  async callTool(name, args, signal, timeoutMs) {
    const result = await this.request(
      'tools/call',
      { name, arguments: args || {} },
      signal,
      timeoutMs
    );
    return result || {};
  }

  /** call 返回解析好的 JSON 对象（工具结果文本是 JSON；解析失败回退文本）。 */
  async call(name, args, signal, timeoutMs) {
    const result = await this.callTool(name, args, signal, timeoutMs);
    const text = toolText(result);
    let payload = null;
    if (text) {
      try {
        payload = JSON.parse(text);
      } catch (err) {
        payload = null;
      }
    }
    return { ok: !result.isError, text, payload, isError: Boolean(result.isError) };
  }
}

export async function verifyConnection(creds) {
  const client = new McpClient(creds.endpoint, creds.key);
  await client.initialize(undefined, VERIFY_TIMEOUT_MS);
  await client.listTools(undefined, VERIFY_TIMEOUT_MS);
  return client;
}

export async function callToolRaw(creds, name, args, signal) {
  const client = new McpClient(creds.endpoint, creds.key);
  const result = await client.callTool(name, args, signal, TOOL_TIMEOUT_MS);
  const text = toolText(result);
  if (result.isError) throw new Error(text || `${name} 执行失败`);
  return { text: text || JSON.stringify(result), taskId: extractTaskID(text) };
}

export async function runToolCall(creds, name, args, signal) {
  const out = await callToolRaw(creds, name, args, signal);
  return clip(out.text, MAX_RESULT_CHARS);
}

/** 判断工具结果是否是「危险操作待审批」：返回 approval_id 或空串。 */
export function approvalIDOf(payload) {
  const record = asRecord(payload);
  if (!record) return '';
  const id = record.approval_id;
  return typeof id === 'string' ? id.trim() : '';
}

/** 从工具结果里取 data（master 惯例：{message, data, task_id, ...}）。 */
export function dataOf(payload) {
  const record = asRecord(payload);
  if (!record) return null;
  if ('data' in record) return record.data;
  return null;
}

/** 统一把任意工具结果压成一行摘要（用于步骤 summary）。 */
export function summarizePayload(payload) {
  const record = asRecord(payload);
  if (!record) return '';
  const msg = typeof record.message === 'string' ? record.message.trim() : '';
  const data = record.data;
  if (Array.isArray(data)) return msg ? `${msg}（${data.length} 条）` : `${data.length} 条`;
  if (data && typeof data === 'object') {
    const keys = Object.keys(data).slice(0, 6).join(', ');
    return msg ? `${msg}（data: ${keys}）` : `data: ${keys}`;
  }
  if (msg) return msg;
  return clip(JSON.stringify(record), 200);
}
