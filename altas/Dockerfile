FROM python:3.13.14-alpine3.23@sha256:9fdbf2e3e82628351513560b121e2ee6ce31cac212be9e070c5a5e2769fb5e76
RUN apk add --no-cache bash
WORKDIR /app
COPY altas.py test_altas.py cuentas.sh ./
CMD ["python", "-u", "altas.py"]
