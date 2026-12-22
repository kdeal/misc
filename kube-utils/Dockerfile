FROM python:3.13-slim AS base
WORKDIR /app
ENV PYTHONUNBUFFERED=1
RUN pip install --no-cache-dir kubernetes

FROM base AS certbot
RUN pip install --no-cache-dir certbot-dns-dnsimple==5.10.0
COPY generate.py .
ENTRYPOINT ["python", "generate.py"]

FROM base AS pihole
RUN pip install --no-cache-dir requests
COPY pihole_generate.py .
ENTRYPOINT ["python", "pihole_generate.py"]
