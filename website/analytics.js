(() => {
  const { projectToken, captureUrl } = document.currentScript.dataset;
  const pageUrl = document.querySelector('link[rel="canonical"]').href;
  // Correlate these events for the lifetime of the page, without browser storage.
  const distinctId = crypto.randomUUID();

  function capture(event, properties = {}) {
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
        properties: {
          $current_url: pageUrl,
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
