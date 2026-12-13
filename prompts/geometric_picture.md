Сгенерируй рисунок к геометрической задаче на языке MetaPost. Результат должен быть в формате SVG. Надписи делай крупнее - 10% от высоты рисунка.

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

3. Вершины задавай только через z: z.A = (0,0); z.B = (4u,0); z.C = (0,3u);
   Переменные без z или с произвольными именами (A, B, C) работают не так, как ожидается.
4. Используй только обычное присваивание =. Оператор := даёт ошибку Improper ':='.
5. Не пиши prologues, input plain, не повторяй outputformat и outputtemplate: окружение уже настроено.
6. Оставляй поля вокруг рисунка так: последняя строка внутри beginfig —
   setbounds currentpicture to (boundingbox currentpicture) enlarged (0.5cm);
   иначе подписи у краёв обрежутся.
7. Каждую переменную присваивай ровно один раз: повторное присваивание даёт Inconsistent equation.
   Центрируй рисунок не масштабом currentpicture, а самими координатами.
8. Точки рисуй макросом dot, подписи — label.lft("A", z.A), label.rt("B", z.B) и подобными.
9. Файл заканчивай строкой end; и не добавляй текст после кода.

Пример готового ответа для задачи «треугольник ABC и высота CH»:

outputformat := "svg";
outputtemplate := "%j.svg";

u := 1cm;

def dot(expr p) =
  fill fullcircle scaled 3pt shifted p;
enddef;

beginfig(1);
  z.A = (-2u, 0);
  z.B = ( 2u, 0);
  z.C = (0.5u, 3u);
  z.H = (0.5u, 0);

  pickup pencircle scaled 0.8pt;
  draw z.A -- z.B -- z.C -- cycle;
  draw z.C -- z.H;

  dot(z.A);
  dot(z.B);
  dot(z.C);
  dot(z.H);

  label.lft("A", z.A);
  label.rt ("B", z.B);
  label.top("C", z.C);
  label.bot("H", z.H);

  setbounds currentpicture to (boundingbox currentpicture) enlarged (0.5cm);
endfig;
end;

Условие задачи: {{task_text}}
