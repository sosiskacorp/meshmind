import React, { useState } from "react";

interface Props {
  defaultName?: string;
  onSave: (nickname: string) => void;
}

export const OnboardingModal: React.FC<Props> = ({ defaultName, onSave }) => {
  const [nickInput, setNickInput] = useState("");

  return (
    <div className="modal-backdrop">
      <form
        className="modal-card narrow"
        onSubmit={(e) => {
          e.preventDefault();
          onSave(nickInput || defaultName || "Разработчик");
        }}
      >
        <h3 style={{ margin: 0 }}>Добро пожаловать в MeshMind</h3>
        <div style={{ fontSize: 13, color: "var(--muted)" }}>
          Укажите ваш никнейм — он автоматически привяжется к создаваемым материалам, сообщениям чата и запросам к ИИ.
        </div>
        <input
          className="input"
          autoFocus
          required
          value={nickInput}
          onChange={(e) => setNickInput(e.target.value)}
          placeholder="Например: Санёк или Семён"
        />
        <button className="btn primary" type="submit" style={{ width: "100%" }}>
          Войти в MeshMind
        </button>
      </form>
    </div>
  );
};
