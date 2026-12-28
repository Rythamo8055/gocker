FROM python:3-alpine
WORKDIR /app
COPY app.py .
RUN mkdir -p public && echo a > public/a.txt
CMD ["python", "-u", "app.py"]
