(() => {
  const button = document.getElementById('guide-check');
  const steps = document.getElementById('guide-steps');
  const result = document.getElementById('guide-result');
  const form = button.form;
  const message = form.elements.namedItem('message');
  const draft = () => new URLSearchParams(['csrf','subject','category','message'].map(k => [k, form.elements.namedItem(k).value]));
  button.hidden = false;
  form.addEventListener('input', () => { result.replaceChildren(); steps.hidden = true; });
  steps.onclick = () => {
    message.value += '\n\nWhat I tried: \nWhat happened: ';
    message.focus();
    const pos = message.value.lastIndexOf('\n');
    message.setSelectionRange(pos,pos);
    steps.hidden = true;
  };
  button.onclick = async () => {
    if (!form.reportValidity()) return;
    const body = draft();
    button.disabled = true;
    let answer;
    try {
      const response = await fetch('/help/suggest',{method:'POST',body});
      if (response.ok) answer = (await response.json()).answer;
    } catch { /* Submission remains available. */ }
    finally { button.disabled = false; }
    if (draft().toString() !== body.toString()) return;
    result.replaceChildren();
    for (const part of (answer || 'No guide found. You can send this to support.').split(/(https:\/\/[^\s]+)/)) {
      if (!part.startsWith('https://')) { result.append(part); continue; }
      const link = document.createElement('a');
      link.href = part; link.target = '_blank'; link.rel = 'noopener noreferrer';
      link.textContent = part.endsWith('.mp4') ? 'Watch video' : 'Open guide';
      result.append(link);
    }
    steps.hidden = message.value.length > 19950;
  };
})();
