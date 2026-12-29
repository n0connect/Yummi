FROM node:22-alpine AS builder
WORKDIR /app
COPY package*.json ./
RUN npm ci --no-audit --no-fund --loglevel=error
COPY . .
# Build-time UI language (en|tr) — read by Vite via import.meta.env in
# ui/src/shared/i18n/strings.ts. Set from the host's YUMMI_LANG (.yummi.conf)
# via docker-compose.yml's build.args; defaults to en for a bare `docker build`.
ARG VITE_YUMMI_LANG=en
ENV VITE_YUMMI_LANG=$VITE_YUMMI_LANG
RUN npm run build

FROM builder AS quality
RUN npm run lint && npm run knip && (unset VITE_YUMMI_LANG; npm test -- --run)

FROM nginx:1.27-alpine
COPY --from=builder /app/dist /usr/share/nginx/html
COPY nginx.conf /etc/nginx/conf.d/default.conf
EXPOSE 80
