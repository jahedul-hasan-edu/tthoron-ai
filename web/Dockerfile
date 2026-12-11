# Web app + admin console: built with Vite, served by nginx, which also forwards API calls.
FROM node:22-alpine AS build
WORKDIR /src
COPY package.json package-lock.json ./
RUN npm ci
COPY . .
# Empty = the browser calls the same origin and nginx forwards to the API.
ARG VITE_API_URL=
ARG VITE_ADMIN_API_URL=
ENV VITE_API_URL=$VITE_API_URL VITE_ADMIN_API_URL=$VITE_ADMIN_API_URL
RUN npm run build

FROM nginx:1.27-alpine
COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build /src/dist /usr/share/nginx/html
EXPOSE 80
