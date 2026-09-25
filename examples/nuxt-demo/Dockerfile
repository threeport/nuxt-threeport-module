# Build from this directory:
#   docker build -t localhost:5001/nuxt-demo:v0.1.0 .
#
# Mirrors qleet-portal's own Dockerfile: this demo exists to prove the module
# against the real deployment shape qleet-portal uses (a Nitro node-server
# bundle on port 3000), without pulling in qleet-portal's unrelated
# Vuetify/Pinia/Redis/auth machinery.
#
# $BUILDPLATFORM pins the build stage to the machine doing the building, so
# --platform only changes the runtime stage. `nuxt build` emits a self-contained
# Nitro bundle of plain JavaScript — no native .node binaries, since nothing in the
# runtime dependencies ships one — so it is architecture-independent and can be
# produced natively and copied into an amd64 image.
FROM --platform=$BUILDPLATFORM node:20-alpine AS build
WORKDIR /app

# `postinstall: nuxt prepare` needs the project sources, which are not copied yet
# at this layer — install with scripts off, then prepare explicitly below. This
# keeps the dependency layer cacheable across source edits.
COPY package.json package-lock.json ./
RUN npm ci --ignore-scripts

COPY . .
RUN npx nuxt prepare && npm run build

FROM node:20-alpine AS runtime
WORKDIR /app
ENV NODE_ENV=production \
    NITRO_HOST=0.0.0.0 \
    NITRO_PORT=3000

# `nuxt build` emits a self-contained Nitro bundle; node_modules is not needed.
COPY --from=build /app/.output ./.output

USER node
EXPOSE 3000
CMD ["node", ".output/server/index.mjs"]
