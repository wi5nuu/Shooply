import http from 'k6/http';
import { check, sleep } from 'k6';
import { randomString, randomIntBetween } from 'https://jslib.k6.io/k6-utils/1.2.0/index.js';

export const options = {
  stages: [
    { duration: '30s', target: 50 },  // Ramp-up
    { duration: '1m', target: 100 },  // Sustained load
    { duration: '30s', target: 0 },   // Ramp-down
  ],
  thresholds: {
    http_req_duration: ['p(95)<200'], // 95% of requests must complete below 200ms
    http_req_failed: ['rate<0.01'],    // Error rate should be less than 1%
  },
};

const BASE_URL = 'http://localhost:8080/api/v1';

export default function () {
  // 1. Browse products (GET /products)
  const resList = http.get(`${BASE_URL}/products?limit=20`);
  check(resList, {
    'list status is 200': (r) => r.status === 200,
  });

  // 2. View random product (GET /products/:id)
  // Assuming we have some IDs from the list or hardcoded for seed
  const productID = 'some-real-uuid-from-seed'; 
  const resDetail = http.get(`${BASE_URL}/products/${productID}`);
  check(resDetail, {
    'detail status is 200': (r) => r.status === 200,
  });

  // 3. Simulated Checkout (Flash Sale pressure)
  // Note: Needs Auth token in real scenario
  
  sleep(1);
}
