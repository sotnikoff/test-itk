import { check } from 'k6';
import { scenario } from 'k6/execution';
import http from 'k6/http';

const url = 'http://api:8080/api/v1';
const rate = Number(__ENV.RATE || 1000);
const seconds = 60;
const total = rate * seconds;

export const options = {
  scenarios: {
    wallet: {
      executor: 'constant-arrival-rate',
      rate,
      timeUnit: '1s',
      duration: `${seconds}s`,
      preAllocatedVUs: 400,
    },
  },
  thresholds: {
    'http_reqs{scenario:wallet}': [`count==${total}`],
    dropped_iterations: ['count==0'],
    http_req_failed: ['rate==0'],
    checks: ['rate==1'],
  },
};

function post(walletId, operationType, amount) {
  return http.post(`${url}/wallet`, JSON.stringify({ walletId, operationType, amount }), {
    headers: { 'Content-Type': 'application/json' },
  });
}

export function setup() {
  const id = crypto.randomUUID();
  const res = post(id, 'DEPOSIT', 1000);
  if (res.status !== 200 || res.json('balance') !== 1000) {
    throw new Error(`setup failed: ${res.status} ${res.body}`);
  }
  return id;
}

export default function (id) {
  const i = scenario.iterationInTest;
  if (i >= total) return;
  const res = i % 2 === 0 ? post(id, 'DEPOSIT', 2) : post(id, 'WITHDRAW', 1);
  check(res, { 'HTTP 200': r => r.status === 200 });
}

export function teardown(id) {
  const res = http.get(`${url}/wallets/${id}`);
  const expected = 1000 + total / 2;
  console.log(`wallet=${id} expected=${expected} actual=${res.body}`);
  check(res, { 'final balance': r => r.status === 200 && r.json('balance') === expected });
}
