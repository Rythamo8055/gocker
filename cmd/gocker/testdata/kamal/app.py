# The app of the test: "worker" writes down every second that it lives, without it there is a page.
import http.server, os, signal, sys, time

if sys.argv[1:] == ['worker']:
    while True:
        with open('/app/storage/beat', 'w') as f:
            f.write('%d %s' % (time.time(), os.environ['GREETING']))
        time.sleep(1)


class Page(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        text = ('%s %s\n' % (os.environ['SITE'], self.path)).encode()
        self.send_response(200)
        self.send_header('Content-Length', str(len(text)))
        self.end_headers()
        self.wfile.write(text)


signal.signal(signal.SIGTERM, lambda *_: os._exit(0))  # the worker does not listen, so it has to be ended
http.server.ThreadingHTTPServer(('', int(os.environ.get('PORT', 3000))), Page).serve_forever()
