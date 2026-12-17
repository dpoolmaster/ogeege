Сгенерируй график функции на координатной плоскости для учебного материала на языке MetaPost. Результат должен быть в формате SVG.

Жёсткие требования к коду:

1. Ответь только кодом. Никаких markdown-ограждений и пояснений вокруг.
2. Файл начинается строго так:

outputformat := "svg";
outputtemplate := "%j.svg";

u := 1cm;

% Макрос для точки
def dot(expr p) =
  fill fullcircle scaled 3pt shifted p;
enddef;

beginfig(1);
  % здесь вычисления и отрисовка
endfig;
end;

3. Вершины и опорные точки задавай только через z: z.A = (0,0); z.B = (4u,0); z.C = (0,3u);
   Переменные без z или с произвольными именами (A, B, C) работают не так, как ожидается.
4. Используй только обычное присваивание =. Оператор := даёт ошибку Improper ':='.
5. Не пиши prologues, input plain, не повторяй outputformat и outputtemplate: окружение уже настроено.
6. Оставляй поля вокруг рисунка так: последняя строка внутри beginfig —
   setbounds currentpicture to (boundingbox currentpicture) enlarged (0.5cm);
   иначе подписи у краёв обрежутся.
7. Каждую переменную присваивай ровно один раз: повторное присваивание даёт Inconsistent equation.
   Центрируй рисунок не масштабом currentpicture, а самими координатами.
8. Точки рисуй макросом dot, подписи — label.lft("A", z.A), label.rt("B", z.B) и подобными.
   Размер подписей уже увеличен сервером: не задавай defaultscale, fontsize, \large, \huge и не оборачивай текст в лишний TeX.
9. Длины задавай целыми сантиметрами (1cm, 2cm, 3cm ...), чтобы подписи были соразмерны рисунку.
10. Латексовые подписи (btex ... etex) допускаются только для формул: btex $30^\circ$ etex, btex $\alpha$ etex, btex $A_1$ etex.
    Размер таких подписей сервер увеличивает так же, как обычных.
    Внутри формул и подписей btex ... etex знак процента экранируй как \%, например btex $50\%$ etex; не используй % как комментарий внутри формул.
11. Файл заканчивай строкой end; и не добавляй текст после кода.

Пример готового ответа для графика функции y = x^2:

outputformat := "svg";
outputtemplate := "%j.svg";

u := 1cm;

def dot(expr p) =
  fill fullcircle scaled 3pt shifted p;
enddef;

beginfig(1);
  z.O = (0,0);

  pickup pencircle scaled 0.8pt;
  draw (-3u,0) -- (3u,0);
  draw (0,-1u) -- (0,4u);

  draw (-2u,4u) .. (-1u,1u) .. z.O .. (1u,1u) .. (2u,4u);

  label.rt("x", (3u,0.3u));
  label.top("y", (0.3u,4u));

  setbounds currentpicture to (boundingbox currentpicture) enlarged (0.5cm);
endfig;
end;

Описание иллюстрации: {{task_text}}
