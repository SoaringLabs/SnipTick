(() => {
  const { projectToken, captureUrl } = document.currentScript.dataset;
  const pageUrl = new URL(document.querySelector('link[rel="canonical"]').href);
  // Correlate these events for the lifetime of the page, without browser storage.
  const distinctId = crypto.randomUUID();
  const maxSessionAgeMs = 24 * 60 * 60 * 1000;
  let sessionStartedAt;
  let sessionId;

  function createSessionId(startedAt) {
    // UUIDv7 uses a 48-bit millisecond timestamp and keeps the UUID variant bits.
    const timestamp = startedAt.toString(16).padStart(12, '0');
    const randomUuid = crypto.randomUUID();
    return `${timestamp.slice(0, 8)}-${timestamp.slice(8)}-7${randomUuid.slice(15)}`;
  }

  function capture(event, properties = {}) {
    const now = Date.now();
    if (!sessionId || now < sessionStartedAt || now - sessionStartedAt >= maxSessionAgeMs) {
      sessionStartedAt = now;
      sessionId = createSessionId(now);
    }

    void fetch(captureUrl, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      credentials: 'omit',
      referrerPolicy: 'no-referrer',
      keepalive: true,
      body: JSON.stringify({
        api_key: projectToken,
        event,
        distinct_id: distinctId,
        timestamp: new Date(now).toISOString(),
        properties: {
          $current_url: pageUrl.href,
          $host: pageUrl.host,
          $pathname: pageUrl.pathname,
          $session_id: sessionId,
          $process_person_profile: false,
          $geoip_disable: true,
          language: document.documentElement.lang,
          ...properties,
        },
      }),
    }).catch(() => {});
  }

  capture('$pageview');

  for (const link of document.querySelectorAll('a[data-posthog-download]')) {
    const trackDownload = (event) => {
      const activatesLink = event.type === 'click' ? event.button === 0 : event.button === 1;
      if (activatesLink && !event.defaultPrevented) {
        capture('download_clicked', { placement: link.dataset.posthogDownload });
      }
    };
    link.addEventListener('click', trackDownload);
    link.addEventListener('auxclick', trackDownload);
  }
})();
