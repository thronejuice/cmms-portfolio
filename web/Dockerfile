FROM node:22-alpine AS build
WORKDIR /app
COPY package*.json ./
RUN npm ci
COPY . .
# Next.js fixes both values when it builds: `http` uses the API, anything else is the demo with data in the browser.
ARG NEXT_PUBLIC_API_MODE=mock
ARG API_URL=http://api:8080
RUN npm run build && npm prune --omit=dev

FROM node:22-alpine
WORKDIR /app
ENV NODE_ENV=production
COPY --from=build --chown=node:node /app ./
USER node
EXPOSE 3000
CMD ["npm", "start"]
