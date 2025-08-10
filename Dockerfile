# Production image
FROM node:20-alpine AS app

ARG PUBLIC_BASE_URL

ENV NODE_ENV=production \
    PORT=3000 \
    PUBLIC_BASE_URL=${PUBLIC_BASE_URL}

WORKDIR /app

# Install production dependencies
COPY package.json package-lock.json ./
RUN npm ci --omit=dev

# Copy source
COPY src ./src

# Run as non-root user
USER node

EXPOSE 3000

# Simple healthcheck using Node (no curl/wget dependency)
HEALTHCHECK --interval=30s --timeout=5s --retries=3 CMD node -e "require('http').get('http://localhost:'+(process.env.PORT||3000)+'/healthz', r=>process.exit(r.statusCode===200?0:1)).on('error',()=>process.exit(1))"

CMD ["node", "src/server.js"]
