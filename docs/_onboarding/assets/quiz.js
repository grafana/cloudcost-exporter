// Reusable quiz widget.
// Markup: <div class="quiz" data-correct="2"> <p class="q">..</p> <button class="opt">..</button>.. <p class="why">..</p> </div>
// data-correct is the zero-based index of the right option.
document.querySelectorAll(".quiz").forEach((quiz) => {
  const correct = Number(quiz.dataset.correct);
  const opts = quiz.querySelectorAll("button.opt");
  opts.forEach((btn, i) => {
    btn.addEventListener("click", () => {
      if (quiz.classList.contains("done")) return;
      btn.classList.add(i === correct ? "right" : "wrong");
      if (i !== correct) return; // let the learner retry until correct
      quiz.classList.add("done");
      opts.forEach((b) => (b.disabled = true));
    });
  });
});
