# 🚀 Shopee Clone - Enterprise E-Commerce Platform

A production-grade, hyper-scale distributed e-commerce solution built with a **Golang (Fiber)** backend and **Next.js 14** frontend. This project demonstrates high-performance architecture, Domain-Driven Design (DDD), and complex event-driven workflows.

---

## 🏗️ System Architecture

The core architecture follows **Clean Architecture** and **DDD** principles, ensuring that business logic remains decoupled from infrastructure.

```mermaid
erDiagram
    users ||--o{ orders : "places"
    users ||--o{ products : "sells"
    categories ||--o{ categories : "sub-category"
    categories ||--o{ products : "categorizes"
    products ||--|{ product_variants : "has"
    products ||--|{ product_images : "shown_by"
    orders ||--|{ order_items : "contains"
    orders ||--|| payments : "paid_by"
    product_variants ||--|| stocks : "tracks_inventory"
```

### Key Technical Pillars:
*   **Backend**: Golang 1.22+ with Fiber v2 (High-throughput, low-latency).
*   **Frontend**: Next.js 14 App Router (React, Tailwind CSS, Framer Motion).
*   **Persistence**: PostgreSQL 16 (Relational Source of Truth).
*   **Caching**: Redis 7 (Distributed Cache & Session Management).
*   **Messaging**: RabbitMQ (Asynchronous Event Processing).
*   **Observability**: OpenTelemetry, Prometheus, and Grafana integration.

---

## ✨ Features & Capabilities

*   **Premium Catalog**: Multi-level categories, Full-Text Search (GIN Index), and cursor-pagination.
*   **Atomic Inventory**: Oversell prevention using Redis Lua scripts and DB-level Advisory Locks.
*   **Secure Auth**: JWT with Refresh Token Rotation, RBAC (Admin/Seller/Buyer), and secure session handling.
*   **Global State**: Frontend state management with Zustand and robust data fetching via React Query.
*   **Premium UX**: Industrial "Glassmorphism" design with smooth micro-animations.

---

## 📊 Visual Showcase

````carousel
![Homepage - Trending Now](file:///C:/Users/Legion/.gemini/antigravity/brain/d26bcf5e-829a-4b4d-95c8-f481d4997dd6/homepage_top_1773748217501.png)
<!-- slide -->
![Product Detail View](file:///C:/Users/Legion/.gemini/antigravity/brain/d26bcf5e-829a-4b4d-95c8-f481d4997dd6/product_detail_page_1773751441868.png)
````

---

## 🚀 Getting Started (How to Run)

Follow these steps to get the entire ecosystem up and running on your local machine.

### 1. Prerequisites
*   [Docker Desktop](https://www.docker.com/products/docker-desktop/) installed and running.
*   [Go 1.22+](https://go.dev/dl/) installed.
*   [Node.js 18+](https://nodejs.org/) installed.

### 2. Environment Setup
Copy the example environment file and initialize the variables:
```bash
cp .env.example .env
```
*(Note: Default settings are pre-configured for local Docker development.)*

### 3. Launch Infrastructure
Start the database, cache, and messaging services:
```bash
docker-compose up -d
```
> [!NOTE]
> PostgreSQL is mapped to **Port 5433** on your host machine to avoid system conflicts.

### 4. Initialize Database (Migrations & Seed)
Apply the SQL schema and populate the catalog with demo products:
```bash
# Apply Migrations manually (if not using 'make')
Get-Content migrations/*.up.sql | docker exec -i shopee-postgres-1 psql -U shopee -d shopee_db

# Seed initial data
go run scripts/seed.go
```

### 5. Start the Application

#### **Backend (Golang)**
```bash
# From the root directory
.\server.exe
# OR
go run cmd/api/main.go
```
*API will be available at:* [http://localhost:8081](http://localhost:8081)

#### **Frontend (Next.js)**
```bash
cd frontend
npm install  # First time setup
npm run dev
```
*Frontend will be available at:* [http://localhost:3000](http://localhost:3000)

---

## 🛠️ Tech Stack Matrix

| Layer | Technology |
| :--- | :--- |
| **Backend** | Fiber, Sqlx, Viper, Zerolog, OTel |
| **Frontend** | Next.js, TypeScript, Tailwind CSS, Lucide |
| **Database** | PostgreSQL, Redis, RabbitMQ |
| **DevOps** | Docker, Docker Compose, Makefile |

---

## 🛡️ License & Author
Built with ❤️ for High-Scale Enterprise Performance.  
[Wisnu Alfian Nur Ashar] - Fullstack Developer.
