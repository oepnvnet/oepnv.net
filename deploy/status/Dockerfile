# syntax=docker/dockerfile:1
# Statusseite (status.oepnv.net): Seite (Svelte, internal/statusseite/seite) und Dienst (cmd/statusseite) in einem
# Abbild. Alle Grundabbilder über den Digest festgelegt.

# Seite: braucht git, weil @oepnvnet/style von GitHub kommt (festgelegt auf einen Commit in package-lock.json)
FROM node:24-bookworm@sha256:2eff7bfe375e165896a9398f15ec98647a1882909c9fb31fca16dd3e1dfe3624 AS seite
WORKDIR /seite
COPY internal/statusseite/seite/package.json internal/statusseite/seite/package-lock.json ./
# npm schreibt GitHub-Abhängigkeiten als ssh:// in package-lock.json; ohne Schlüssel geht es nur über HTTPS
RUN git config --global url."https://github.com/".insteadOf "ssh://git@github.com/"  && npm ci --no-audit --no-fund
COPY internal/statusseite/seite/ ./
RUN npx vite build

FROM golang:1.27-bookworm@sha256:d4287285014a0f2664e06158c254c19ac707abbdc2120e66cf6a5b6b6d29ed8f AS bau
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/statusseite cmd/statusseite
COPY internal/statusseite internal/statusseite
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /statusseite ./cmd/statusseite

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
COPY --from=bau /statusseite /statusseite
COPY --from=seite /seite/dist /seite
USER nonroot
EXPOSE 8080
ENTRYPOINT ["/statusseite"]
